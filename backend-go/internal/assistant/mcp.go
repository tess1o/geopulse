package assistant

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"slices"
	"uuid"
)

// The Model Context Protocol: other programs give the tools to their own model. It is JSON-RPC, one message in each request.
// There are no sessions and no messages from the server, both of which the protocol leaves to it. So a restart of the backend
// disturbs nobody.

var protocols = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"} // the latest first

const (
	mcpDescription = "Read the authenticated GeoPulse user's timeline, current status, visited places, digests and statistics, planned trips, notes, photos, weather, and shared friend location data."

	mcpInstructions = "Use GeoPulse tools to answer questions about the authenticated user's location history. Resolve relative dates with getTodayDate first. " +
		"Use SELF by default. Use FRIEND only when the user asks about a friend and the friend is available through the listAccessible* tools. " +
		"When the user names a place, city or country, call searchVisitedPlaces first to get its exact name or type and id. " +
		"When the user names a period such as a trip, call listTimelineLabels to get its dates. " +
		"Prefer getPeriodDigest for month or year summaries, getStatistics or the stats tools for other summaries, and timeline/list tools for detailed events. " +
		"Use searchTimeline to find days by what happened. Use getCurrentStatus for where the user is now."
)

type rpcRequest struct {
	Version string         `json:"jsonrpc"`
	ID      jsontext.Value `json:"id"`
	Method  string         `json:"method"`
	Params  jsontext.Value `json:"params"`
}

type rpcResponse struct {
	Version string         `json:"jsonrpc"`
	ID      jsontext.Value `json:"id"`
	Result  any            `json:"result,omitzero"`
	Error   *rpcError      `json:"error,omitzero"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return e.Message }

const (
	parseError     = -32700
	invalidRequest = -32600
	unknownMethod  = -32601
	invalidParams  = -32602
)

// Message answers a message of an MCP client, or returns nil when it needs no answer.
func (s *Service) Message(ctx context.Context, userID uuid.UUID, text []byte) (*rpcResponse, error) {
	answer := &rpcResponse{Version: "2.0", ID: jsontext.Value("null")}
	var q rpcRequest
	if err := json.Unmarshal(text, &q); err != nil {
		answer.Error = &rpcError{parseError, "Unable to parse the JSON message"}
		return answer, nil
	}
	if q.ID == nil || q.Method == "" && q.Version == "2.0" { // a notification, or the answer to a question nobody has asked
		return nil, nil
	}
	answer.ID = q.ID
	var err error
	switch {
	case q.Version != "2.0":
		err = &rpcError{invalidRequest, "Invalid jsonrpc version"}
	case q.ID.Kind() != '"' && q.ID.Kind() != '0':
		answer.ID, err = jsontext.Value("null"), &rpcError{invalidRequest, "Invalid request id"}
	default:
		answer.Result, err = s.method(ctx, userID, &q)
	}
	if e, ok := errors.AsType[*rpcError](err); ok {
		answer.Result, answer.Error, err = nil, e, nil
	}
	return answer, err
}

func (s *Service) method(ctx context.Context, userID uuid.UUID, q *rpcRequest) (any, error) {
	switch q.Method {
	case "initialize":
		var p struct {
			Protocol string `json:"protocolVersion"`
		}
		if err := q.read(&p); err != nil {
			return nil, err
		}
		if !slices.Contains(protocols, p.Protocol) {
			p.Protocol = protocols[0]
		}
		return map[string]any{
			"protocolVersion": p.Protocol, "capabilities": map[string]any{"tools": map[string]any{}}, "instructions": mcpInstructions,
			"serverInfo": map[string]any{"name": "GeoPulse", "title": "GeoPulse MCP", "version": s.version, "description": mcpDescription},
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": jsontext.Value(mcpTools)}, nil
	case "tools/call":
		return s.useByMCP(ctx, userID, q)
	}
	return nil, &rpcError{unknownMethod, "Unsupported method: " + q.Method}
}

func (q *rpcRequest) read(v any) error {
	if q.Params == nil {
		return nil
	}
	if err := json.Unmarshal(q.Params, v); err != nil {
		return &rpcError{invalidParams, "Invalid params"}
	}
	return nil
}

type mcpText struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type mcpResult struct {
	IsError bool      `json:"isError"`
	Content []mcpText `json:"content"`
}

func (s *Service) useByMCP(ctx context.Context, userID uuid.UUID, q *rpcRequest) (any, error) {
	var p struct {
		Name      string         `json:"name"`
		Arguments jsontext.Value `json:"arguments"`
	}
	if err := q.read(&p); err != nil {
		return nil, err
	}
	if tools[p.Name] == nil {
		return nil, &rpcError{invalidParams, "Invalid tool name: " + p.Name}
	}
	answer, err := s.call(ctx, userID, p.Name, p.Arguments)
	if f, ok := errors.AsType[*failure](err); ok {
		return mcpResult{IsError: true, Content: []mcpText{{"text", f.Error()}}}, nil
	}
	if err != nil {
		return nil, err
	}
	result := mcpResult{Content: []mcpText{}}
	switch answer.Kind() {
	case '"':
		var text string
		err = json.Unmarshal(answer, &text)
		result.Content = append(result.Content, mcpText{"text", text})
	case '[': // each item is a text of its own
		var items []jsontext.Value
		err = json.Unmarshal(answer, &items)
		for _, item := range items {
			result.Content = append(result.Content, mcpText{"text", string(item)})
		}
	default:
		result.Content = append(result.Content, mcpText{"text", string(answer)})
	}
	return result, err
}
