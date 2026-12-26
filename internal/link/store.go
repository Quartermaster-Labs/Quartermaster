package link

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const storeFile = "machines.json"

// Machine is one paired machine as this one remembers it.
type Machine struct {
	// Key is the hash of its public key, and the only thing that identifies it.
	Key string `json:"key"`
	// Name is what the user calls it here. Unique among the paired machines.
	Name string `json:"name"`
	// Addresses are host:port, the one that worked last first.
	Addresses []string `json:"addresses"`
	// Access is what it may do on THIS machine.
	Access   Access    `json:"access"`
	PairedAt time.Time `json:"pairedAt"`
	// NoAuto keeps it out of the machines Auto may choose from.
	NoAuto bool `json:"noAuto,omitempty"`
}

// ID is the short form of the key used in URLs. A lookup handle, never proof.
func (m Machine) ID() string { return shortID(m.Key) }

func shortID(key string) string { return key[:min(12, len(key))] }

type storeData struct {
	// Port is the one the listener got, kept so the addresses others remember
	// stay right.
	Port int `json:"port,omitempty"`
	// Auto: requests to the Auto address are answered, by a machine chosen for
	// each. Off until the user turns it on.
	Auto bool `json:"auto,omitempty"`
	// Borrow is the ID of the machine that answers for models this one does not
	// have, "" for none.
	Borrow   string    `json:"borrow,omitempty"`
	Machines []Machine `json:"machines"`
}

type store struct {
	path string
	mu   sync.Mutex
	data storeData
}

func openStore(dir string) (*store, error) {
	s := &store{path: filepath.Join(dir, storeFile)}
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &s.data); err != nil {
		return nil, fmt.Errorf("reading %s: %w", s.path, err)
	}
	// An access level this build does not know must not read as some access.
	for i := range s.data.Machines {
		if !s.data.Machines[i].Access.Valid() {
			s.data.Machines[i].Access = AccessNone
		}
	}
	return s, nil
}

// update changes the data and writes it. On a write error the change is undone,
// so what is in force is always what is on disk.
func (s *store) update(fn func(*storeData) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.data.clone()
	if err := fn(&next); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFile(s.path, raw); err != nil {
		return err
	}
	s.data = next
	return nil
}

func (d storeData) clone() storeData {
	d.Machines = slices.Clone(d.Machines)
	for i := range d.Machines {
		d.Machines[i].Addresses = slices.Clone(d.Machines[i].Addresses)
	}
	return d
}

func (s *store) snapshot() storeData {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.data.clone()
}

func (s *store) byKey(key string) (Machine, bool) {
	for _, m := range s.snapshot().Machines {
		if m.Key == key {
			return m, true
		}
	}
	return Machine{}, false
}

func (d *storeData) index(id string) int {
	return slices.IndexFunc(d.Machines, func(m Machine) bool { return m.ID() == id || m.Key == id })
}

// cleanName keeps a name fit for a list, a log line and an address: one line, no
// spaces around it, no @ and no control characters.
func cleanName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < ' ' || r == '@' || r == 0x7f {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if r := []rune(name); len(r) > 40 {
		name = strings.TrimSpace(string(r[:40]))
	}
	return name
}

// freeName returns name, or name-2, name-3 while another machine has it.
func (d *storeData) freeName(name, key string) string {
	if name = cleanName(name); name == "" {
		name = "machine"
	}
	taken := func(n string) bool {
		return slices.ContainsFunc(d.Machines, func(m Machine) bool { return m.Key != key && strings.EqualFold(m.Name, n) })
	}
	out := name
	for i := 2; taken(out); i++ {
		out = fmt.Sprintf("%s-%d", name, i)
	}
	return out
}

// remember adds a machine, or renews one already known. Its name and place in
// the list survive pairing again.
func (d *storeData) remember(m Machine) {
	if i := d.index(m.Key); i >= 0 {
		m.Name, m.NoAuto = d.Machines[i].Name, d.Machines[i].NoAuto
		d.Machines[i] = m
		return
	}
	m.Name = d.freeName(m.Name, m.Key)
	d.Machines = append(d.Machines, m)
}

// mergeAddresses puts the fresh addresses first and keeps a few old ones: a
// laptop's home address is still right when it comes back.
func mergeAddresses(fresh, old []string) []string {
	var out []string
	for _, a := range slices.Concat(fresh, old) {
		if a != "" && !slices.Contains(out, a) {
			out = append(out, a)
		}
	}
	return out[:min(len(out), 12)]
}
