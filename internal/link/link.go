// Package link connects Quartermasters on different machines.
//
// Each machine has a key of its own. Pairing makes two machines remember each
// other's key, once, with a code read off one screen and typed on the other.
// From then on they talk over TLS with both ends checked against the remembered
// keys: no password, no certificate authority, no relay. Tailscale, a home
// network or a VPN only has to carry the connection; being on it grants nothing.
//
// The door is a port of its own (DefaultPort). The dashboard and the API trust
// addresses, and normally answer to this machine only; opening them to a network
// so that a second machine can reach them would hand them to everyone on it. The
// link port answers nobody but a paired machine, and is open only while there is
// something to answer (Manager.syncListener).
//
//   - identity.go  this machine's key
//   - store.go     the paired machines, on disk
//   - pairing.go   the code and the exchange
//   - client.go    reaching a paired machine at whichever address works
//   - manager.go   the listener, the status poll, and the API the server uses
//   - addr.go      which addresses this machine can be reached at
//
// What a paired machine may do here is its Access, and is set per machine on
// each side: pairing alone gives nothing away in the other direction.
package link

// Proto is raised when the wire format changes in a way an older build cannot read.
const Proto = 1

// DefaultPort is the link port when nothing else is configured. The addresses a
// machine hands out carry the port, so another one works as well.
const DefaultPort = 1252

// Access is what a paired machine may do on this one.
type Access string

const (
	// AccessNone knows the machine and lets it do nothing. What the side that
	// typed the code starts with when it shares nothing.
	AccessNone Access = "none"
	// AccessModels lets it use the inference API.
	AccessModels Access = "models"
	// AccessFull adds the dashboard, and with it launch arguments and downloads:
	// as much as sitting at this machine.
	AccessFull Access = "full"
)

// Valid reports whether a is one of the three.
func (a Access) Valid() bool { return a == AccessNone || a == AccessModels || a == AccessFull }
