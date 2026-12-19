package provider

import (
	"encoding/json"
	"time"
)

// ParkedSignIns are one computer's sign-ins of Stay's kind, kept in a
// sync's file for it (SignIns.Parked).
type ParkedSignIns struct {
	// Name is the computer's, as the Usage page names it.
	Name string `json:"name,omitempty"`
	// At is when the set last changed: a sign-in added, renewed or gone.
	At time.Time `json:"at"`
	// Plugins are the sign-ins, by plugin-auth.json key.
	Plugins map[string]json.RawMessage `json:"plugins"`
}

// TakenSignIns says another computer took a parked set (SignIns.Taken).
type TakenSignIns struct {
	// By is the name of the computer that took it.
	By string    `json:"by,omitempty"`
	At time.Time `json:"at"`
	// Hashes are the taken sign-ins' (credHash): the computer they came
	// from lets go of each one still as it was.
	Hashes []string `json:"hashes"`
	// Done: the computer they came from let go of them.
	Done bool `json:"done,omitempty"`
}
