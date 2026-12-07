package mcptools

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/facetivo/facetivo/server/internal/business/accounts"
	"github.com/facetivo/facetivo/server/internal/business/conversations"
	"github.com/facetivo/facetivo/server/internal/platform/httpx"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type Handler struct {
	db              *sql.DB
	users           *accounts.UserService
	threads         *conversations.Service
	publicOrigin    string
	workbenchOrigin string
	mcp             http.Handler
}

type serverKey struct{}

func New(db *sql.DB, users *accounts.UserService, threads *conversations.Service, publicOrigin, workbenchOrigin string) *Handler {
	h := &Handler{db: db, users: users, threads: threads, publicOrigin: publicOrigin, workbenchOrigin: workbenchOrigin}
	transport := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		server, _ := r.Context().Value(serverKey{}).(*mcp.Server)
		return server
	}, &mcp.StreamableHTTPOptions{
		Stateless:                    true,
		JSONResponse:                 true,
		MaxRequestBodyBytes:          4 << 20,
		PropagateRequestCancellation: true,
		// An explicitly configured public HTTPS origin may proxy into a loopback listener.
		DisableLocalhostProtection: strings.HasPrefix(publicOrigin, "https://"),
	})
	h.mcp = http.NewCrossOriginProtection().Handler(transport)
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	origin, err := h.origin(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if supplied := r.Header.Get("Origin"); supplied != "" && supplied != origin {
		httpx.Fail(w, r, httpx.ErrForbidden)
		return
	}
	raw := strings.Fields(r.Header.Get("Authorization"))
	if len(raw) != 2 || !strings.EqualFold(raw[0], "Bearer") || !strings.HasPrefix(raw[1], accessPrefix) || len(raw[1]) > 128 {
		rejectToken(w, r, origin)
		return
	}
	ctx := r.Context()
	hash := sha256.Sum256([]byte(raw[1]))
	var grantID, userID string
	var approved []byte
	err = h.db.QueryRowContext(ctx, `SELECT g.id,g.user_id,g.workspaces FROM mcp_oauth_access_tokens a JOIN mcp_oauth_grants g ON g.id=a.grant_id
		WHERE a.token_hash=$1 AND g.resource=$2 AND a.expires_at>now() AND g.expires_at>now()`,
		hash[:], origin+ResourcePath).Scan(&grantID, &userID, &approved)
	if errors.Is(err, sql.ErrNoRows) {
		rejectToken(w, r, origin)
		return
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	actor, err := h.users.Get(ctx, userID)
	if errors.Is(err, httpx.ErrNotFound) {
		rejectToken(w, r, origin)
		return
	}
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if !h.active(actor) {
		httpx.Fail(w, r, httpx.ErrForbidden)
		return
	}
	var workspaces []conversations.MCPWorkspace
	if err := json.Unmarshal(approved, &workspaces); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	server, err := h.server(ctx, actor, grantID, httpx.LocaleOptional(r), workspaces)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	ctx = httpx.WithActor(ctx, actor)
	ctx = context.WithValue(ctx, serverKey{}, server)
	h.mcp.ServeHTTP(w, r.WithContext(ctx))
}

func rejectToken(w http.ResponseWriter, r *http.Request, origin string) {
	challenge := `Bearer realm="Facetivo MCP", resource_metadata="` + origin + ResourceMeta + `", scope="` + toolScope + `"`
	if r.Header.Get("Authorization") != "" {
		challenge += `, error="invalid_token"`
	}
	w.Header().Set("WWW-Authenticate", challenge)
	httpx.Fail(w, r, httpx.NewError(http.StatusUnauthorized, "unauthorized", "Authorize access to Facetivo."))
}

// Upstream tool definitions may request that an argument also appear in a transport
// header. Facetivo's MCP clients send all arguments in the body.
func bodyOnlySchema(raw json.RawMessage) json.RawMessage {
	if !bytes.Contains(raw, []byte(`"x-mcp-header"`)) {
		return raw
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var schema any
	if err := decoder.Decode(&schema); err != nil {
		return raw
	}
	stripTransportHeaders(schema)
	encoded, _ := json.Marshal(schema)
	return encoded
}

func stripTransportHeaders(schema any) {
	switch value := schema.(type) {
	case map[string]any:
		delete(value, "x-mcp-header")
		for key, child := range value {
			switch key {
			case "properties", "patternProperties", "$defs", "definitions", "dependentSchemas", "dependencies":
				if named, ok := child.(map[string]any); ok {
					for _, sub := range named {
						stripTransportHeaders(sub)
					}
				}
			case "const", "enum", "default", "examples", "example":
				// These are literal values, including any object keys they contain.
			default:
				stripTransportHeaders(child)
			}
		}
	case []any:
		for _, sub := range value {
			stripTransportHeaders(sub)
		}
	}
}

func toolError(err error) *mcp.CallToolResult {
	err = httpx.PublicError(err)
	result := map[string]any{"error": err.Error()}
	var failure *httpx.Error
	if errors.As(err, &failure) {
		result["code"] = failure.Code
		if len(failure.Fields) != 0 {
			result["fields"] = failure.Fields
		}
	}
	payload, _ := json.Marshal(result)
	return &mcp.CallToolResult{
		IsError:           true,
		Content:           []mcp.Content{&mcp.TextContent{Text: string(payload)}},
		StructuredContent: result,
	}
}
