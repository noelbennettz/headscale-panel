package web

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/gofiber/fiber/v3"

	"headscale-panel/internal/auth"
	"headscale-panel/internal/version"
)

// Streamable HTTP MCP endpoint: stateless JSON-RPC 2.0 over POST. The
// transport only needs request/response, so GET (the optional SSE stream) is
// answered with 405 and no session id is issued.
const (
	mcpDefaultProtocol = "2025-06-18"
	mcpJSONRPCVersion  = "2.0"
)

var mcpProtocolVersions = map[string]bool{
	"2024-11-05": true,
	"2025-03-26": true,
	"2025-06-18": true,
}

type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *mcpError       `json:"error,omitempty"`
}

func mcpIDOrNull(id json.RawMessage) json.RawMessage {
	if len(bytes.TrimSpace(id)) == 0 {
		return json.RawMessage("null")
	}
	return id
}

func (h *handlers) mcpGet(c fiber.Ctx) error {
	c.Set(fiber.HeaderAllow, "POST")
	return c.Status(fiber.StatusMethodNotAllowed).JSON(fiber.Map{
		"error": "this MCP endpoint is stateless; POST JSON-RPC 2.0 requests to it",
	})
}

func (h *handlers) mcp(c fiber.Ctx) error {
	body := bytes.TrimSpace(c.Body())
	if len(body) == 0 {
		return c.JSON(mcpResponse{
			JSONRPC: mcpJSONRPCVersion,
			ID:      json.RawMessage("null"),
			Error:   &mcpError{Code: -32700, Message: "parse error: empty body"},
		})
	}
	principal := principalOf(c)
	if body[0] == '[' {
		var batch []mcpRequest
		if err := json.Unmarshal(body, &batch); err != nil {
			return c.JSON(mcpResponse{
				JSONRPC: mcpJSONRPCVersion,
				ID:      json.RawMessage("null"),
				Error:   &mcpError{Code: -32700, Message: "parse error"},
			})
		}
		if len(batch) == 0 {
			return c.JSON(mcpResponse{
				JSONRPC: mcpJSONRPCVersion,
				ID:      json.RawMessage("null"),
				Error:   &mcpError{Code: -32600, Message: "invalid request: empty batch"},
			})
		}
		out := make([]mcpResponse, 0, len(batch))
		for _, req := range batch {
			if resp := h.mcpHandle(principal, req); resp != nil {
				out = append(out, *resp)
			}
		}
		if len(out) == 0 {
			return c.Status(fiber.StatusAccepted).Send(nil)
		}
		return c.JSON(out)
	}
	var req mcpRequest
	if err := json.Unmarshal(body, &req); err != nil {
		return c.JSON(mcpResponse{
			JSONRPC: mcpJSONRPCVersion,
			ID:      json.RawMessage("null"),
			Error:   &mcpError{Code: -32700, Message: "parse error"},
		})
	}
	resp := h.mcpHandle(principal, req)
	if resp == nil {
		return c.Status(fiber.StatusAccepted).Send(nil)
	}
	return c.JSON(resp)
}

func (h *handlers) mcpHandle(p auth.Principal, req mcpRequest) *mcpResponse {
	notification := len(bytes.TrimSpace(req.ID)) == 0
	respondError := func(code int, message string) *mcpResponse {
		if notification {
			return nil
		}
		return &mcpResponse{
			JSONRPC: mcpJSONRPCVersion,
			ID:      mcpIDOrNull(req.ID),
			Error:   &mcpError{Code: code, Message: message},
		}
	}
	respondResult := func(result any) *mcpResponse {
		if notification {
			return nil
		}
		return &mcpResponse{JSONRPC: mcpJSONRPCVersion, ID: mcpIDOrNull(req.ID), Result: result}
	}

	if req.JSONRPC != mcpJSONRPCVersion || req.Method == "" {
		return respondError(-32600, "invalid request")
	}
	if strings.HasPrefix(req.Method, "notifications/") {
		return respondResult(map[string]any{})
	}

	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if len(req.Params) > 0 && !bytes.Equal(bytes.TrimSpace(req.Params), []byte("null")) {
			if err := json.Unmarshal(req.Params, &params); err != nil {
				return respondError(-32602, "invalid params")
			}
		}
		protocol := mcpDefaultProtocol
		if mcpProtocolVersions[params.ProtocolVersion] {
			protocol = params.ProtocolVersion
		}
		return respondResult(fiber.Map{
			"protocolVersion": protocol,
			"capabilities":    fiber.Map{"tools": fiber.Map{"listChanged": false}},
			"serverInfo":      fiber.Map{"name": "headscale-panel", "version": version.Version},
			"instructions": "Tools operate the local Headscale server through this panel. " +
				"Only tools allowed by this token's permissions and zones are listed. " +
				"Mutating tools take effect immediately; check_policy validates a policy without saving it.",
		})

	case "ping":
		return respondResult(fiber.Map{})

	case "tools/list":
		tools := make([]fiber.Map, 0, len(operations))
		for _, tool := range operations {
			if !operationAllowed(p, tool) {
				continue
			}
			tools = append(tools, fiber.Map{
				"name":        tool.Name,
				"description": tool.Description,
				"inputSchema": tool.Schema,
			})
		}
		return respondResult(fiber.Map{"tools": tools})

	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || strings.TrimSpace(params.Name) == "" {
			return respondError(-32602, "invalid params: name is required")
		}
		tool, ok := operationByName(params.Name)
		if !ok {
			return respondError(-32602, "unknown tool "+params.Name)
		}
		result, err := h.invokeOperation(p, tool, params.Arguments)
		if err != nil {
			_, message := opErrorStatus(err)
			return respondResult(fiber.Map{
				"content": []fiber.Map{{"type": "text", "text": message}},
				"isError": true,
			})
		}
		encoded, marshalErr := json.Marshal(result)
		if marshalErr != nil {
			return respondResult(fiber.Map{
				"content": []fiber.Map{{"type": "text", "text": marshalErr.Error()}},
				"isError": true,
			})
		}
		return respondResult(fiber.Map{
			"content": []fiber.Map{{"type": "text", "text": string(encoded)}},
			"isError": false,
		})

	default:
		return respondError(-32601, "method not found: "+req.Method)
	}
}
