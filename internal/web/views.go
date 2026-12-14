package web

import "headscale-panel/internal/hsc"

// nodeView is the API shape of a node: epoch seconds, never-null slices and
// the display name precomputed so every page shows the same one.
type nodeView struct {
	ID              uint64   `json:"id"`
	Name            string   `json:"name"`
	Hostname        string   `json:"hostname"`
	User            string   `json:"user"`
	UserID          uint64   `json:"user_id"`
	Addresses       []string `json:"addresses"`
	Online          bool     `json:"online"`
	LastSeen        int64    `json:"last_seen"`
	Expiry          int64    `json:"expiry"`
	CreatedAt       int64    `json:"created_at"`
	Tags            []string `json:"tags"`
	ApprovedRoutes  []string `json:"approved_routes"`
	AvailableRoutes []string `json:"available_routes"`
	SubnetRoutes    []string `json:"subnet_routes"`
	Ephemeral       bool     `json:"ephemeral"`
}

func toNodeView(node hsc.Node) nodeView {
	view := nodeView{
		ID:              node.ID,
		Name:            node.DisplayName(),
		Hostname:        node.Name,
		Addresses:       nonNil(node.IPAddresses),
		Online:          node.Online,
		LastSeen:        hsc.Epoch(node.LastSeen),
		Expiry:          hsc.Epoch(node.Expiry),
		CreatedAt:       hsc.Epoch(node.CreatedAt),
		Tags:            nonNil(node.Tags),
		ApprovedRoutes:  nonNil(node.ApprovedRoutes),
		AvailableRoutes: nonNil(node.AvailableRoutes),
		SubnetRoutes:    nonNil(node.SubnetRoutes),
		Ephemeral:       node.Ephemeral,
	}
	if node.User != nil {
		view.User = node.User.Name
		view.UserID = node.User.ID
	}
	return view
}

type userView struct {
	ID          uint64 `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
	CreatedAt   int64  `json:"created_at"`
}

func toUserView(user hsc.User) userView {
	return userView{
		ID:          user.ID,
		Name:        user.Name,
		DisplayName: user.DisplayName,
		Email:       user.Email,
		CreatedAt:   hsc.Epoch(user.CreatedAt),
	}
}

type keyView struct {
	ID         uint64   `json:"id"`
	Key        string   `json:"key"`
	User       string   `json:"user"`
	UserID     uint64   `json:"user_id"`
	Reusable   bool     `json:"reusable"`
	Ephemeral  bool     `json:"ephemeral"`
	Used       bool     `json:"used"`
	Expiration int64    `json:"expiration"`
	CreatedAt  int64    `json:"created_at"`
	Tags       []string `json:"tags"`
}

func toKeyView(key hsc.PreAuthKey) keyView {
	view := keyView{
		ID:         key.ID,
		Key:        key.Key,
		Reusable:   key.Reusable,
		Ephemeral:  key.Ephemeral,
		Used:       key.Used,
		Expiration: hsc.Epoch(key.Expiration),
		CreatedAt:  hsc.Epoch(key.CreatedAt),
		Tags:       nonNil(key.ACLTags),
	}
	if key.User != nil {
		view.User = key.User.Name
		view.UserID = key.User.ID
	}
	return view
}
