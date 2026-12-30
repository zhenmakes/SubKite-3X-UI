// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package xui

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"regexp"
	"strings"
)

const (
	maxNodes    = 512
	maxInbounds = 2048
	// The inbound response can include client lists and embedded settings.
	maxInboundBody = 4 << 20
)

// Inventory contains only the display and selection fields of a complete read.
type Inventory struct {
	Nodes    []Node
	Inbounds []Inbound
}

// Node describes a remote node. The panel itself is not included in Nodes.
type Node struct {
	ID      int
	Name    string
	Enabled bool
	Status  string // online, offline or unknown
}

type Inbound struct {
	ID       int
	NodeID   int // zero for the panel, -1 for an unresolvable remote origin
	Remark   string
	Protocol string
	Port     int
	Enabled  bool
}

// Decode only the fields used for selection and display. In particular, the
// response message, addresses, keys, credentials and clients stay private.
type remoteNode struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Enable *bool  `json:"enable"`
	Status string `json:"status"`
}

type remoteInbound struct {
	ID             int    `json:"id"`
	NodeID         int    `json:"nodeId"`
	OriginNodeGUID string `json:"originNodeGuid"`
	Remark         string `json:"remark"`
	Protocol       string `json:"protocol"`
	Port           int    `json:"port"`
	Enable         *bool  `json:"enable"`
}

// Inventory reads both lists within a single deadline. No partially read
// inventory can be mistaken for an empty or complete one.
func (c Client) Inventory(ctx context.Context, baseURL, token string) (Inventory, error) {
	p, err := c.panel(baseURL, token)
	if err != nil {
		return Inventory{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	nodes, err := readList[remoteNode](ctx, p, "nodes/list", maxBody, maxNodes)
	if err != nil {
		return Inventory{}, err
	}
	out := Inventory{Nodes: make([]Node, 0, len(nodes))}
	seen := make(map[int]bool, len(nodes))
	for _, n := range nodes {
		if n.ID < 1 || n.ID > math.MaxInt32 || seen[n.ID] || n.Enable == nil {
			return Inventory{}, invalid
		}
		seen[n.ID] = true
		state := "unknown"
		switch n.Status {
		case "online", "offline":
			state = n.Status
		}
		out.Nodes = append(out.Nodes, Node{ID: n.ID, Name: p.shortLabel(n.Name), Enabled: *n.Enable, Status: state})
	}

	inbounds, err := readList[remoteInbound](ctx, p, "inbounds/list", maxInboundBody, maxInbounds)
	if err != nil {
		return Inventory{}, err
	}
	out.Inbounds = make([]Inbound, 0, len(inbounds))
	clear(seen)
	for _, in := range inbounds {
		if in.ID < 1 || in.ID > math.MaxInt32 || seen[in.ID] || in.Enable == nil ||
			in.NodeID < 0 || in.NodeID > math.MaxInt32 || in.Port < 1 || in.Port > 65535 || in.Protocol == "" {
			return Inventory{}, invalid
		}
		seen[in.ID] = true
		if in.NodeID == 0 && in.OriginNodeGUID != "" {
			in.NodeID = -1
		}
		out.Inbounds = append(out.Inbounds, Inbound{
			ID: in.ID, NodeID: in.NodeID, Remark: p.shortLabel(in.Remark),
			Protocol: protocolName(in.Protocol), Port: in.Port, Enabled: *in.Enable,
		})
	}
	return out, nil
}

func readList[T any](ctx context.Context, p *panel, endpoint string, size int64, count int) ([]T, error) {
	data, err := p.get(ctx, endpoint, size)
	if err != nil {
		return nil, err
	}
	var reply struct {
		Success bool            `json:"success"`
		Obj     json.RawMessage `json:"obj"`
	}
	if json.Unmarshal(data, &reply) != nil || !reply.Success {
		return nil, invalid
	}
	// Unmarshal validated the complete JSON. Decode the array incrementally
	// so a large number of tiny rows cannot cause an unbounded allocation.
	dec := json.NewDecoder(bytes.NewReader(reply.Obj))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('[') {
		return nil, invalid
	}
	var entries []T
	for dec.More() {
		var row T
		if len(entries) >= count || dec.Decode(&row) != nil {
			return nil, invalid
		}
		entries = append(entries, row)
	}
	return entries, nil
}

// Free-form labels may include configuration, IP addresses or echoed secrets.
// Drop a suspect label as a whole rather than publishing any of its prefix.
var shortText = regexp.MustCompile(`^[\p{Han}A-Za-z0-9][\p{Han}A-Za-z0-9 _-]{0,31}$`)
var sensitiveText = regexp.MustCompile(`(?i)bearer|password|passwd|secret|token|credential|private|api[ _-]?key|密码|令牌|密钥|私钥|[a-z0-9]{16}|[0-9]{9}`)

func (p *panel) shortLabel(s string) string {
	s = strings.Trim(s, " ")
	if !shortText.MatchString(s) || sensitiveText.MatchString(s) {
		return ""
	}
	lower := strings.ToLower(s)
	if strings.Contains(lower, strings.ToLower(p.token)) {
		return ""
	}
	for _, segment := range strings.Split(p.path, "/") {
		if segment != "" && strings.Contains(lower, strings.ToLower(segment)) {
			return ""
		}
	}
	return s
}

func protocolName(s string) string {
	switch s {
	case "vless", "vmess", "trojan", "shadowsocks", "wireguard", "http", "socks", "mixed", "dokodemo-door", "tun", "hysteria", "hysteria2":
		return s
	}
	return "unknown"
}
