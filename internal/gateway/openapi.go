package gateway

import (
	"encoding/json"
	"strings"
)

// OpenAPISpec generates an OpenAPI 3.1.0 schema for `fleetdeck serve`, ready
// to import into Meta Muse Custom Connectors, ChatGPT Actions, or any
// personal agent platform.
func OpenAPISpec(serverURL, version string) []byte {
	if version == "" {
		version = "dev"
	}
	serverURL = strings.TrimRight(serverURL, "/")
	sessionParam := []any{map[string]any{
		"name":        "name",
		"in":          "path",
		"required":    true,
		"description": "Managed session name (e.g. shop-lead) or session ID prefix from getFleetBoard",
		"schema":      map[string]any{"type": "string"},
	}}
	fromBody := map[string]any{
		"content": map[string]any{
			"application/json": map[string]any{
				"schema": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"from": map[string]any{"type": "string", "description": "Your agent name or role (e.g. Meta Muse)"},
					},
				},
			},
		},
	}
	okResp := func(desc string) map[string]any {
		return map[string]any{"200": map[string]any{"description": desc}}
	}

	spec := map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":       "fleetdeck Personal Agent Gateway",
			"version":     version,
			"description": "Monitor and steer Claude Code, OpenAI Codex, and Google Antigravity sessions across all machines. Prefer talking to a project's lead session first.",
		},
		"servers": []any{
			map[string]any{"url": serverURL},
		},
		"security": []any{
			map[string]any{"bearerAuth": []any{}},
		},
		"components": map[string]any{
			"securitySchemes": map[string]any{
				"bearerAuth": map[string]any{
					"type":        "http",
					"scheme":      "bearer",
					"description": "Bearer token from `fleetdeck serve` (stored in ~/.config/fleetdeck/api-token)",
				},
			},
		},
		"paths": map[string]any{
			"/api/v1/status": map[string]any{
				"get": map[string]any{
					"operationId": "getFleetStatus",
					"summary":     "Concise status summary and items that need the user across all machines",
					"responses":   okResp("Fleet status notes and items waiting on the user"),
				},
			},
			"/api/v1/board": map[string]any{
				"get": map[string]any{
					"operationId": "getFleetBoard",
					"summary":     "List every reachable Claude Code, Codex, and Antigravity session",
					"responses":   okResp("All reachable sessions with engine, role, state, note, and latest reply"),
				},
			},
			"/api/v1/sessions/{name}": map[string]any{
				"get": map[string]any{
					"operationId": "getSession",
					"summary":     "Read one session in full, including its complete latest reply and status note",
					"parameters":  sessionParam,
					"responses":   okResp("Full session details"),
				},
			},
			"/api/v1/sessions/{name}/send": map[string]any{
				"post": map[string]any{
					"operationId": "sendSessionMessage",
					"summary":     "Send a message or brief to a session (delivers immediately on this machine or queues via the hub)",
					"parameters":  sessionParam,
					"requestBody": map[string]any{
						"required": true,
						"content": map[string]any{
							"application/json": map[string]any{
								"schema": map[string]any{
									"type":     "object",
									"required": []string{"message"},
									"properties": map[string]any{
										"message": map[string]any{"type": "string", "description": "What to tell the session"},
										"from":    map[string]any{"type": "string", "description": "Your agent name or role (e.g. Meta Muse)"},
									},
								},
							},
						},
					},
					"responses": okResp("Delivery or hub queue result"),
				},
			},
			"/api/v1/sessions/{name}/nudge": map[string]any{
				"post": map[string]any{
					"operationId": "nudgeSession",
					"summary":     "Nudge a session to read its newest messages and continue its task",
					"parameters":  sessionParam,
					"requestBody": fromBody,
					"responses":   okResp("Nudge result"),
				},
			},
			"/api/v1/sessions/{name}/restart": map[string]any{
				"post": map[string]any{
					"operationId": "restartSession",
					"summary":     "Restart a managed session on its existing conversation",
					"parameters":  sessionParam,
					"requestBody": fromBody,
					"responses":   okResp("Restart result"),
				},
			},
			"/api/v1/sessions/{name}/stop": map[string]any{
				"post": map[string]any{
					"operationId": "stopSession",
					"summary":     "Stop and pause a session until started or messaged again",
					"parameters":  sessionParam,
					"requestBody": fromBody,
					"responses":   okResp("Stop result"),
				},
			},
			"/api/v1/requests": map[string]any{
				"get": map[string]any{
					"operationId": "listRecentRequests",
					"summary":     "List recent actions sent to sessions and their delivery outcomes",
					"responses":   okResp("Recent request results"),
				},
			},
		},
	}
	b, _ := json.MarshalIndent(spec, "", "  ")
	return append(b, '\n')
}

// GitHubOpenAPISpec generates a zero-server OpenAPI 3.1.0 connector spec that
// points directly at https://api.github.com for the user's private hub repo.
// Cloud personal agents (such as Meta Muse running in Muse Secure VM) can use
// this spec with a fine-grained GitHub PAT scoped to the hub repo, requiring
// zero open ports or tunnels on any user machine.
func GitHubOpenAPISpec(hubRepo, controllerName string) []byte {
	hubRepo = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(hubRepo), "https://github.com/"), ".git")
	if controllerName == "" {
		controllerName = "muse"
	}
	spec := map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":   "fleetdeck Cloud Hub Connector (" + hubRepo + ")",
			"version": "v1",
			"description": "Zero-server cloud connector for fleetdeck via GitHub API on private hub " + hubRepo +
				". Authenticate with a fine-grained GitHub Personal Access Token scoped ONLY to " + hubRepo + " (Contents: Read and Write). " +
				"Your controller name in controllers.json is \"" + controllerName + "\". When committing a request file, base64-encode:\n" +
				"from: " + controllerName + "\nby: Meta Muse\naction: message\n---\n<your message>\n",
		},
		"servers": []any{
			map[string]any{"url": "https://api.github.com"},
		},
		"security": []any{
			map[string]any{"githubToken": []any{}},
		},
		"components": map[string]any{
			"securitySchemes": map[string]any{
				"githubToken": map[string]any{
					"type":        "http",
					"scheme":      "bearer",
					"description": "Fine-grained GitHub PAT with Contents Read/Write on " + hubRepo,
				},
			},
		},
		"paths": map[string]any{
			"/repos/" + hubRepo + "/contents/STATUS.md": map[string]any{
				"get": map[string]any{
					"operationId": "readStatusMarkdown",
					"summary":     "Read STATUS.md (every project's lead, workers, and status notes)",
					"responses":   map[string]any{"200": map[string]any{"description": "GitHub file content JSON (base64 encoded)"}},
				},
			},
			"/repos/" + hubRepo + "/contents/board.json": map[string]any{
				"get": map[string]any{
					"operationId": "readBoardJSON",
					"summary":     "Read board.json from the board branch (pass ref=board)",
					"parameters": []any{
						map[string]any{"name": "ref", "in": "query", "required": true, "schema": map[string]any{"type": "string", "default": "board"}},
					},
					"responses": map[string]any{"200": map[string]any{"description": "Structured board JSON"}},
				},
			},
			"/repos/" + hubRepo + "/contents/requests/{session}/{filename}": map[string]any{
				"put": map[string]any{
					"operationId": "queueSessionRequest",
					"summary":     "Commit a request file (e.g. filename 20261229-140000-message.md) for a session",
					"parameters": []any{
						map[string]any{"name": "session", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
						map[string]any{"name": "filename", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					},
					"requestBody": map[string]any{
						"required": true,
						"content": map[string]any{
							"application/json": map[string]any{
								"schema": map[string]any{
									"type":     "object",
									"required": []string{"message", "content"},
									"properties": map[string]any{
										"message": map[string]any{"type": "string", "description": "Git commit message"},
										"content": map[string]any{"type": "string", "description": "Base64-encoded fleetdeck request markdown (`from: " + controllerName + "\\naction: message\\n---\\n...`)"},
									},
								},
							},
						},
					},
					"responses": map[string]any{"201": map[string]any{"description": "Request queued on the hub"}},
				},
			},
		},
	}
	b, _ := json.MarshalIndent(spec, "", "  ")
	return append(b, '\n')
}
