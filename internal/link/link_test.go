package link

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

type testMachine struct {
	*Manager
	addr string
}

func startMachine(t *testing.T, serve func(Machine, http.ResponseWriter, *http.Request)) testMachine {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	m, err := New(Options{Dir: t.TempDir(), Port: port, Host: "127.0.0.1", Version: "test", Serve: serve, Info: func() any { return map[string]int{"n": 7} }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return testMachine{m, fmt.Sprintf("127.0.0.1:%d", port)}
}

func pairUp(t *testing.T, shows, types testMachine, there, here Access) Machine {
	t.Helper()
	o, err := shows.Offer(there)
	if err != nil {
		t.Fatal(err)
	}
	mc, err := types.Pair(t.Context(), cleanCode(o.Code), []string{shows.addr}, here)
	if err != nil {
		t.Fatal(err)
	}
	return mc
}

func get(m testMachine, id, path string) (int, string, error) {
	rt, _, err := m.Transport(id)
	if err != nil {
		return 0, "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://"+Host+path, nil)
	res, err := rt.RoundTrip(req)
	if err != nil {
		return 0, "", err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b), nil
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 200 {
		if ok() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("never happened: %s", what)
}

func TestLink_PairAndCall(t *testing.T) {
	desk := startMachine(t, func(m Machine, w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s %s %s", m.Access, r.Proto, r.URL.Path)
	})
	laptop := startMachine(t, nil)
	mc := pairUp(t, desk, laptop, AccessModels, AccessNone)

	code, body, err := get(laptop, mc.ID(), "/v1/models")
	if err != nil || code != 200 || body != "models HTTP/2.0 /v1/models" {
		t.Fatalf("call = %d %q %v", code, body, err)
	}
	eventually(t, "the laptop hears what it may do", func() bool {
		st := laptop.Machines()[0]
		return st.Online && st.Reachable && st.Status.Access == AccessModels && string(st.Status.Info) == `{"n":7}`
	})
	// The laptop shares nothing, so its port stays shut, and the desk still knows
	// it is there from being asked.
	if on, _ := laptop.Listening(); on {
		t.Error("the laptop opened its port though nothing may come in")
	}
	eventually(t, "the desk sees the laptop", func() bool {
		st := desk.Machines()[0]
		return st.Online && !st.Reachable && st.Status.Info == nil
	})
}

func TestLink_StrangerIsRefused(t *testing.T) {
	called := false
	desk := startMachine(t, func(Machine, http.ResponseWriter, *http.Request) { called = true })
	friend, stranger := startMachine(t, nil), startMachine(t, nil)
	mc := pairUp(t, desk, friend, AccessFull, AccessNone)

	// The stranger knows the address and the machine's key, everything but a code.
	if err := stranger.store.update(func(d *storeData) error {
		d.remember(Machine{Key: mc.Key, Name: "desk", Addresses: []string{desk.addr}, Access: AccessNone})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	stranger.startPeer(mc.Key)
	if code, body, err := get(stranger, mc.ID(), "/api/catalog"); err != nil || code != 403 || called {
		t.Fatalf("stranger got %d %q %v, handler called: %v", code, body, err, called)
	}
	eventually(t, "the stranger is told", func() bool { s := stranger.Machines()[0]; return s.Removed && !s.Online })

	// Without a key at all there is not even a connection.
	conn, err := (&http.Client{Timeout: 3 * time.Second}).Get("http://" + desk.addr + "/api/catalog")
	if err == nil && conn.StatusCode == 200 {
		t.Error("plain http was answered")
	}
}

func TestLink_WrongCodesRunOut(t *testing.T) {
	desk, laptop := startMachine(t, nil), startMachine(t, nil)
	o, err := desk.Offer(AccessFull)
	if err != nil {
		t.Fatal(err)
	}
	for range offerTries {
		_, err := laptop.Pair(t.Context(), strings.Repeat("A", codeLen), []string{desk.addr}, AccessNone)
		var said *pairRefused
		if !errors.As(err, &said) {
			t.Fatalf("wrong code: %v", err)
		}
	}
	if _, err := laptop.Pair(t.Context(), cleanCode(o.Code), []string{desk.addr}, AccessNone); err == nil {
		t.Fatal("the right code still worked after too many wrong ones")
	}
	if len(desk.Machines())+len(laptop.Machines()) != 0 {
		t.Error("a machine was remembered without pairing")
	}
}

func TestLink_CodeWorksOnce(t *testing.T) {
	desk, a, b := startMachine(t, nil), startMachine(t, nil), startMachine(t, nil)
	o, _ := desk.Offer(AccessModels)
	code := cleanCode(o.Code)
	for range 2 { // the answer to the first try can get lost
		if _, err := a.Pair(t.Context(), code, []string{desk.addr}, AccessNone); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := b.Pair(t.Context(), code, []string{desk.addr}, AccessNone); err == nil {
		t.Error("a second machine used the same code")
	}
	if n := len(desk.Machines()); n != 1 {
		t.Errorf("%d machines, want 1", n)
	}
	// Removed is removed, though its code is minutes old.
	if err := desk.Remove(desk.Machines()[0].ID()); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Pair(t.Context(), code, []string{desk.addr}, AccessNone); err == nil {
		t.Error("a removed machine came back with its old code")
	}
}

// The proof signs the keys of this connection, so one made for a machine in the
// middle does not open the machine behind it.
func TestLink_ProofIsBoundToBothKeys(t *testing.T) {
	p := proofOf("K7QFK7QFK7QF", "client", "laptop", "middle")
	if goodProof(p, "K7QFK7QFK7QF", "client", "laptop", "desk") || goodProof(p, "K7QFK7QFK7QF", "client", "middle", "desk") ||
		goodProof(p, "K7QFK7QFK7QF", "server", "laptop", "middle") {
		t.Error("a proof was accepted for other keys or the other role")
	}
	if !goodProof(p, "K7QFK7QFK7QF", "client", "laptop", "middle") {
		t.Error("the right proof was refused")
	}
}

func TestLink_RemovingEndsWhatRuns(t *testing.T) {
	started, ended := make(chan struct{}), make(chan struct{})
	desk := startMachine(t, func(_ Machine, w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done()
		close(ended)
	})
	laptop := startMachine(t, nil)
	mc := pairUp(t, desk, laptop, AccessModels, AccessNone)
	go get(laptop, mc.ID(), "/v1/chat/completions")
	<-started
	if err := desk.Remove(desk.Machines()[0].ID()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	case <-time.After(3 * time.Second):
		t.Fatal("an answer went on after its machine was removed")
	}
	if on, _ := desk.Listening(); on {
		t.Error("the port stayed open with nobody left to come in")
	}
}

func TestLink_SurvivesRestartAndAddressChange(t *testing.T) {
	serve := func(_ Machine, w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok") }
	desk, laptop := startMachine(t, serve), startMachine(t, nil)
	mc := pairUp(t, desk, laptop, AccessModels, AccessNone)
	laptop.Close()

	// A dead address and one where somebody else answers come first.
	other := startMachine(t, serve)
	if _, err := other.Offer(AccessNone); err != nil {
		t.Fatal(err)
	}
	st, _ := laptop.store.byKey(mc.Key)
	laptop.setAddresses(st, []string{"127.0.0.1:1", other.addr, desk.addr})
	again, err := New(laptop.opt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(again.Close)
	if again.key != laptop.key {
		t.Fatal("the machine has a new key after a restart")
	}
	if code, body, err := get(testMachine{Manager: again}, mc.ID(), "/v1/models"); err != nil || code != 200 || body != "ok" {
		t.Fatalf("call = %d %q %v", code, body, err)
	}
	eventually(t, "the address that worked comes first", func() bool {
		now, _ := again.store.byKey(mc.Key)
		return now.Addresses[0] == desk.addr
	})
}

func TestLink_ChangeAccess(t *testing.T) {
	desk := startMachine(t, func(m Machine, w http.ResponseWriter, _ *http.Request) { io.WriteString(w, string(m.Access)) })
	laptop := startMachine(t, nil)
	mc := pairUp(t, desk, laptop, AccessModels, AccessNone)
	id := desk.Machines()[0].ID()
	set := func(a Access) {
		if err := desk.Change(id, nil, &a); err != nil {
			t.Fatal(err)
		}
	}
	set(AccessFull)
	if _, body, _ := get(laptop, mc.ID(), "/x"); body != "full" {
		t.Errorf("after full: %q", body)
	}
	bad := Access("root")
	if desk.Change(id, nil, &bad) == nil {
		t.Error("an unknown access was stored")
	}
	name := "  my @laptop\n"
	if err := desk.Change(id, &name, nil); err != nil || desk.Machines()[0].Name != "my laptop" {
		t.Errorf("rename: %v, %q", err, desk.Machines()[0].Name)
	}
}

// askAgain repeats the pairing request of m, as it was sent the first time.
func askAgain(t *testing.T, m testMachine, addr, code string) int {
	t.Helper()
	conn, err := m.dialTLS(t.Context(), addr, "")
	if err != nil {
		return 0
	}
	defer conn.Close()
	body, _ := json.Marshal(pairMessage{Proto: Proto, Name: "again", Proof: proofOf(cleanCode(code), "client", m.key, keyOf(conn.ConnectionState().PeerCertificates[0]))})
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, "https://"+machineHost+pairPath, bytes.NewReader(body))
	res, err := transportOver(conn).RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func TestLink_UsedCodeGivesNothingBack(t *testing.T) {
	desk, laptop := startMachine(t, nil), startMachine(t, nil)
	o, err := desk.Offer(AccessFull)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := laptop.Pair(t.Context(), cleanCode(o.Code), []string{desk.addr}, AccessNone); err != nil {
		t.Fatal(err)
	}
	id, none := desk.Machines()[0].ID(), AccessNone
	if err := desk.Change(id, nil, &none); err != nil {
		t.Fatal(err)
	}
	if code := askAgain(t, laptop, desk.addr, o.Code); code != 200 {
		t.Errorf("the answer to a repeat: %d", code)
	}
	if got := desk.Machines()[0].Access; got != AccessNone {
		t.Errorf("access after a repeat: %s", got)
	}
	if err := desk.Remove(id); err != nil {
		t.Fatal(err)
	}
	askAgain(t, laptop, desk.addr, o.Code)
	if n := len(desk.Machines()); n != 0 {
		t.Errorf("a removed machine let itself back in: %d", n)
	}
}

func TestLink_PortClosesAfterACodeIsUsed(t *testing.T) {
	defer func(d time.Duration) { repeatLife = d }(repeatLife)
	repeatLife = 100 * time.Millisecond
	desk, laptop := startMachine(t, nil), startMachine(t, nil)
	pairUp(t, desk, laptop, AccessNone, AccessNone)
	eventually(t, "the port closes", func() bool { on, _ := desk.Listening(); return !on })
}

func TestParseLink(t *testing.T) {
	for _, tc := range []struct {
		text, addr string
		want       []string
	}{
		{"qm://K7QF-9XRT-2MNP@100.64.1.2:1252,192.168.1.5:1252", "", []string{"100.64.1.2:1252", "192.168.1.5:1252"}},
		{" k7qf 9xrt 2mnp ", "desk", []string{"desk:1252"}},
		{"K7QF9XRT2MNP", "https://192.168.1.5:1300/", []string{"192.168.1.5:1300"}},
	} {
		code, addrs, err := ParseLink(tc.text, tc.addr)
		if err != nil || code != "K7QF9XRT2MNP" || !slices.Equal(addrs, tc.want) {
			t.Errorf("ParseLink(%q, %q) = %q %v %v", tc.text, tc.addr, code, addrs, err)
		}
	}
	for _, bad := range [][2]string{{"K7QF", "desk"}, {"K7QF9XRT2MNP", ""}, {"", ""}} {
		if _, _, err := ParseLink(bad[0], bad[1]); err == nil {
			t.Errorf("ParseLink(%q, %q) was accepted", bad[0], bad[1])
		}
	}
}

func TestRankAddresses(t *testing.T) {
	var ips []netip.Addr
	for _, s := range []string{"127.0.0.1", "192.168.1.5", "169.254.3.4", "fe80::1", "100.100.1.2", "8.8.8.8", "192.168.1.5"} {
		ips = append(ips, netip.MustParseAddr(s))
	}
	want := []string{"100.100.1.2:9", "192.168.1.5:9", "8.8.8.8:9"}
	if got := rankAddresses(ips, 9); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestNewCode(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		c := newCode()
		if cleanCode(showCode(c)) != c || len(c) != codeLen || seen[c] {
			t.Fatalf("bad code %q", c)
		}
		seen[c] = true
	}
}
