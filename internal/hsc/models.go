// Package hsc runs the local headscale CLI and turns its JSON into the shapes
// the panel renders. Every headscale argument is a separate argv entry; no
// request value is ever evaluated by a shell.
package hsc

import (
	"bytes"
	"encoding/json"
	"time"
)

// Timestamp is headscale's protobuf timestamp, {seconds, nanos}. A missing or
// zero timestamp is the zero time.Time, which the API reports as null.
type Timestamp struct {
	time.Time
}

// UnmarshalJSON accepts the object headscale emits, null, and the RFC3339
// string protojson uses in some builds.
func (t *Timestamp) UnmarshalJSON(data []byte) error {
	if len(data) == 0 || bytes.Equal(data, []byte("null")) {
		t.Time = time.Time{}
		return nil
	}
	var object struct {
		Seconds int64 `json:"seconds"`
		Nanos   int32 `json:"nanos"`
	}
	if err := json.Unmarshal(data, &object); err == nil {
		if object.Seconds == 0 && object.Nanos == 0 {
			t.Time = time.Time{}
			return nil
		}
		t.Time = time.Unix(object.Seconds, int64(object.Nanos)).UTC()
		return nil
	}
	var text string
	if err := json.Unmarshal(data, &text); err != nil {
		return err
	}
	if text == "" {
		t.Time = time.Time{}
		return nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return err
	}
	t.Time = parsed.UTC()
	return nil
}

// User is a headscale user.
type User struct {
	ID          uint64    `json:"id"`
	Name        string    `json:"name"`
	DisplayName string    `json:"display_name"`
	Email       string    `json:"email"`
	CreatedAt   Timestamp `json:"created_at"`
}

// Node is a machine registered with headscale. Fields the server does not
// send stay at their zero values.
type Node struct {
	ID              uint64    `json:"id"`
	Name            string    `json:"name"`
	GivenName       string    `json:"given_name"`
	MachineKey      string    `json:"machine_key"`
	NodeKey         string    `json:"node_key"`
	IPAddresses     []string  `json:"ip_addresses"`
	User            *User     `json:"user"`
	LastSeen        Timestamp `json:"last_seen"`
	Expiry          Timestamp `json:"expiry"`
	CreatedAt       Timestamp `json:"created_at"`
	Online          bool      `json:"online"`
	Ephemeral       bool      `json:"ephemeral"`
	ApprovedRoutes  []string  `json:"approved_routes"`
	AvailableRoutes []string  `json:"available_routes"`
	SubnetRoutes    []string  `json:"subnet_routes"`
	Tags            []string  `json:"tags"`
}

// DisplayName prefers given_name, which is the name an operator set, and falls
// back to the hostname the machine reported.
func (n Node) DisplayName() string {
	if n.GivenName != "" {
		return n.GivenName
	}
	if n.Name != "" {
		return n.Name
	}
	return "-"
}

// PreAuthKey is a headscale pre-authentication key. The list endpoint masks the
// key; only the create response carries the full value.
type PreAuthKey struct {
	ID         uint64    `json:"id"`
	Key        string    `json:"key"`
	User       *User     `json:"user"`
	Reusable   bool      `json:"reusable"`
	Ephemeral  bool      `json:"ephemeral"`
	Used       bool      `json:"used"`
	Expiration Timestamp `json:"expiration"`
	CreatedAt  Timestamp `json:"created_at"`
	ACLTags    []string  `json:"acl_tags"`
}

// Epoch returns the timestamp in seconds, or 0 for "not set". The browser is
// the only side that knows the reader's time zone, so the API sends numbers.
func Epoch(t Timestamp) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}
