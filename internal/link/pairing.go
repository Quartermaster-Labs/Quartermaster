package link

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// Pairing.
//
// One machine shows a code, the other sends it back. The code itself never
// crosses the network: each side sends an HMAC, keyed with the code, over the
// public keys BOTH ends of this TLS connection have proven they hold. Someone in
// the middle ends two connections with a key of its own, so the keys the two
// sides sign differ and neither proof fits the other. The code is 60 random
// bits, so recording a proof and trying codes against it leads nowhere either.

const (
	// The letters and digits nobody mixes up when reading a code aloud.
	codeAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
	codeLen      = 12
	offerLife    = 10 * time.Minute
	offerTries   = 10
	// maxPairing is how many may be trying codes at the same moment.
	maxPairing = 16
	linkScheme = "qm://"
	pairPath   = "/link/pair"
)

// repeatLife is how long the port stays open after a code was used, for the answer
// to reach a machine that knocks at every address at once.
var repeatLife = 20 * time.Second

// Offer is a code waiting to be used.
type Offer struct {
	Code string
	// Link is the code with this machine's addresses, for pasting.
	Link    string
	Access  Access
	Expires time.Time
}

type offer struct {
	code    string
	access  Access
	expires time.Time
	tries   int
	// usedBy may ask again: the answer to its first try can get lost. It is only
	// told again, and gets nothing it has lost since.
	usedBy string
}

func (o *offer) open(now time.Time) bool { return o != nil && now.Before(o.expires) }

func newCode() string {
	b := make([]byte, codeLen)
	rand.Read(b) // never fails (crypto/rand)
	for i := range b {
		b[i] = codeAlphabet[b[i]&31]
	}
	return string(b)
}

// showCode groups the code in fours.
func showCode(code string) string {
	var parts []string
	for c := range slices.Chunk([]byte(code), 4) {
		parts = append(parts, string(c))
	}
	return strings.Join(parts, "-")
}

func cleanCode(s string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(codeAlphabet, r) {
			return r
		}
		return -1
	}, strings.ToUpper(s))
}

// ParseLink reads what the user pasted or typed: the whole link, or a code and
// an address in either field.
func ParseLink(text, address string) (code string, addrs []string, err error) {
	text = strings.TrimSpace(text)
	if len(text) >= len(linkScheme) && strings.EqualFold(text[:len(linkScheme)], linkScheme) {
		text = text[len(linkScheme):]
	}
	head, tail, ok := strings.Cut(text, "@")
	if ok {
		address = tail
	}
	code = cleanCode(head)
	if len(code) != codeLen {
		return "", nil, fmt.Errorf("the code has %d letters and digits", codeLen)
	}
	for _, a := range strings.Split(address, ",") {
		if a = withPort(a); a != "" {
			addrs = append(addrs, a)
		}
	}
	if len(addrs) == 0 {
		return "", nil, errors.New("the address of the other machine is missing")
	}
	return code, addrs[:min(len(addrs), 12)], nil
}

type pairMessage struct {
	Proto     int      `json:"proto"`
	Name      string   `json:"name"`
	Addresses []string `json:"addresses,omitempty"`
	Proof     string   `json:"proof"`
}

func proofOf(code, role, clientKey, serverKey string) string {
	h := hmac.New(sha256.New, []byte(code))
	fmt.Fprintf(h, "quartermaster link %d\n%s\n%s\n%s\n", Proto, role, clientKey, serverKey)
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

func goodProof(got, code, role, clientKey, serverKey string) bool {
	return hmac.Equal([]byte(got), []byte(proofOf(code, role, clientKey, serverKey)))
}

// Offer starts pairing: the returned code may be used once in the next ten
// minutes, by one machine, which then has the given access here. A new offer
// replaces the last one.
func (m *Manager) Offer(access Access) (Offer, error) {
	if !access.Valid() {
		return Offer{}, fmt.Errorf("unknown access %q", access)
	}
	o := &offer{code: newCode(), access: access, expires: time.Now().Add(offerLife)}
	m.mu.Lock()
	m.offer = o
	m.mu.Unlock()
	if err := m.syncListener(); err != nil {
		m.CancelOffer()
		return Offer{}, err
	}
	time.AfterFunc(offerLife+time.Second, func() { _ = m.syncListener() })
	shown, _ := m.currentOffer()
	return shown, nil
}

// CancelOffer withdraws the code.
func (m *Manager) CancelOffer() {
	m.mu.Lock()
	m.offer = nil
	m.mu.Unlock()
	_ = m.syncListener()
}

// currentOffer is the code still waiting to be used.
func (m *Manager) currentOffer() (Offer, bool) {
	m.mu.Lock()
	if !m.offer.open(time.Now()) || m.offer.usedBy != "" {
		m.mu.Unlock()
		return Offer{}, false
	}
	o := *m.offer
	m.mu.Unlock()
	code := showCode(o.code)
	return Offer{Code: code, Link: linkScheme + code + "@" + strings.Join(m.Addresses(), ","), Access: o.access, Expires: o.expires}, true
}

// servePair answers the machine the code was typed on.
func (m *Manager) servePair(w http.ResponseWriter, r *http.Request, clientKey string) {
	var in pairMessage
	if r.Method != http.MethodPost || json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in) != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if in.Proto != Proto {
		http.Error(w, "the two machines run versions of Quartermaster that cannot be paired, update both", http.StatusConflict)
		return
	}

	code, first, err := m.takeOffer(clientKey, in)
	if errors.Is(err, errBadCode) {
		m.warnf("pairing: refused %s, wrong or expired code", r.RemoteAddr)
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	if err == nil && first {
		err = m.met(clientKey, in.Name)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(pairMessage{Proto: Proto, Name: m.Name(), Addresses: m.Addresses(), Proof: proofOf(code, "server", clientKey, m.key)})
}

var errBadCode = errors.New("the code is wrong or has run out")

// takeOffer checks the proof and, the first time, lets the machine in. Both under
// one lock: a code grants its access exactly once, so whatever is taken away
// afterwards stays away, however often the request is repeated.
func (m *Manager) takeOffer(clientKey string, in pairMessage) (code string, first bool, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o := m.offer
	if !o.open(time.Now()) || (o.usedBy != "" && o.usedBy != clientKey) {
		return "", false, errBadCode
	}
	if !goodProof(in.Proof, o.code, "client", clientKey, m.key) {
		if o.tries++; o.tries >= offerTries {
			m.offer = nil
			m.warnf("pairing: too many wrong codes, the code was withdrawn")
		}
		return "", false, errBadCode
	}
	if o.usedBy != "" {
		return o.code, false, nil
	}
	mc := Machine{Key: clientKey, Name: in.Name, Addresses: mergeAddresses(in.Addresses, nil), Access: o.access, PairedAt: time.Now()}
	if err := m.store.update(func(d *storeData) error { d.remember(mc); return nil }); err != nil {
		return "", false, err
	}
	o.usedBy = clientKey
	o.expires = time.Now().Add(repeatLife)
	time.AfterFunc(repeatLife+time.Second, func() { _ = m.syncListener() })
	return o.code, true, nil
}

// Pair uses a code shown on another machine. access is what that machine may do
// on this one. Every address is tried at once, each to the end: at one of them a
// different Quartermaster may be listening, which will not know the code.
func (m *Manager) Pair(ctx context.Context, code string, addrs []string, access Access) (Machine, error) {
	if !access.Valid() {
		return Machine{}, fmt.Errorf("unknown access %q", access)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	type result struct {
		m   Machine
		err error
	}
	results := make(chan result, len(addrs))
	var wg sync.WaitGroup
	for _, a := range addrs {
		wg.Go(func() {
			got, err := m.pairAt(ctx, a, code)
			results <- result{got, err}
		})
	}
	go func() { wg.Wait(); close(results) }()

	var failed error
	for res := range results {
		if res.err != nil {
			// An answer says more than an address nobody is at.
			var said *pairRefused
			if failed == nil || errors.As(res.err, &said) {
				failed = res.err
			}
			continue
		}
		cancel()
		res.m.Access, res.m.PairedAt = access, time.Now()
		res.m.Addresses = mergeAddresses(res.m.Addresses, addrs)
		if err := m.remember(res.m); err != nil {
			return Machine{}, err
		}
		kept, _ := m.store.byKey(res.m.Key)
		return kept, nil
	}
	return Machine{}, failed
}

// pairRefused is an answer from a Quartermaster, as opposed to no answer.
type pairRefused struct{ said string }

func (e *pairRefused) Error() string { return e.said }

func (m *Manager) pairAt(ctx context.Context, addr, code string) (Machine, error) {
	conn, err := m.dialTLS(ctx, addr, "")
	if err != nil {
		return Machine{}, fmt.Errorf("no Quartermaster answers at %s: %w", addr, err)
	}
	defer conn.Close()
	serverKey := keyOf(conn.ConnectionState().PeerCertificates[0])
	if serverKey == m.key {
		return Machine{}, &pairRefused{"this is the code of this machine, type it on the other one"}
	}
	body, _ := json.Marshal(pairMessage{Proto: Proto, Name: m.Name(), Addresses: m.Addresses(), Proof: proofOf(code, "client", m.key, serverKey)})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+machineHost+pairPath, bytes.NewReader(body))
	if err != nil {
		return Machine{}, err
	}
	res, err := transportOver(conn).RoundTrip(req)
	if err != nil {
		return Machine{}, fmt.Errorf("pairing at %s: %w", addr, err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 16<<10))
	if err != nil {
		return Machine{}, err
	}
	if res.StatusCode != http.StatusOK {
		return Machine{}, &pairRefused{strings.TrimSpace(string(data))}
	}
	var out pairMessage
	if json.Unmarshal(data, &out) != nil || !goodProof(out.Proof, code, "server", m.key, serverKey) {
		return Machine{}, &pairRefused{"the machine at " + addr + " does not know this code"}
	}
	return Machine{Key: serverKey, Name: out.Name, Addresses: mergeAddresses([]string{addr}, out.Addresses)}, nil
}
