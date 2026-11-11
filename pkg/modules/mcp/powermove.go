// Vikunja is a to-do list application to facilitate your life.
// Copyright 2018-present Vikunja and contributors. All rights reserved.
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"code.vikunja.io/api/pkg/config"
	"code.vikunja.io/api/pkg/models"
	"code.vikunja.io/api/pkg/modules/humabridge"
	"code.vikunja.io/api/pkg/modules/powermove"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func newPowermoveStore() (*powermove.Store, error) {
	mode := "0"
	if config.PowermoveEphemeral.Get() != nil {
		mode = config.PowermoveEphemeral.GetString()
	}
	if value, set := os.LookupEnv("VIKUNJA_POWERMOVE_EPHEMERAL"); set {
		mode = value
	}
	ephemeral, err := powermove.ParseEphemeral(mode)
	if err != nil {
		return nil, err
	}
	path := config.PowermovePath.GetString()
	if path == "" {
		path = "files/powermove"
	}
	if ephemeral {
		path = config.PowermoveTemporaryPath.GetString()
		if !filepath.IsAbs(path) {
			return nil, powermove.ErrInvalid
		}
	}
	resolved, err := filepath.Abs(config.ResolvePath(path))
	if err != nil {
		return nil, powermove.ErrUnavailable
	}
	return powermove.New(resolved, ephemeral)
}

type powermoveArgs struct {
	Action     string                `json:"action"`
	ID         string                `json:"id"`
	Revision   int64                 `json:"revision"`
	Scope      string                `json:"scope"`
	TaskIDs    []int64               `json:"task_ids"`
	Checkpoint *powermove.Checkpoint `json:"checkpoint"`
	Go         bool                  `json:"go"`
}

var powermoveSpec = makePowermoveSpec()

func makePowermoveSpec() *toolSpec {
	var schema jsonschema.Schema
	if err := json.Unmarshal([]byte(`{
        "type":"object", "additionalProperties":false, "required":["action"],
        "properties": {
            "action":{"type":"string","enum":["start","read","checkpoint","advance","end"]},
            "id":{"type":"string","pattern":"^[A-Z2-7]{26}$"},
            "revision":{"type":"integer","minimum":1},
            "scope":{"type":"string","minLength":1,"maxLength":2048},
            "task_ids":{"type":"array","items":{"type":"integer","minimum":1},"minItems":1,"maxItems":500,"uniqueItems":true},
            "go":{"type":"boolean","description":"Set true only for the user's explicit Go instruction for the currently presented task."},
            "checkpoint":{"type":"object","additionalProperties":false,"required":["rule_version","rules","approvals","outcome"],"properties":{
                "rule_version":{"type":"integer","minimum":1},
                "rules":{"type":"string","maxLength":8192},
                "approvals":{"type":"string","maxLength":8192},
                "outcome":{"type":"string","maxLength":8192},
                "resource_ids":{"type":"array","maxItems":500,"items":{"type":"integer","minimum":1}}
            }}
        }
    }`), &schema); err != nil {
		panic(err)
	}
	return mustResolveSpec("powermove", &schema)
}

func (m *Module) powermoveAuthorized(token *models.APIToken) bool {
	reader, exists := m.index["tasks_read"]
	return exists && token != nil && token.OwnerID > 0 && m.authorized(reader, token)
}

func (m *Module) installPowermoveTool(server *mcp.Server, token *models.APIToken) {
	if !m.powermoveAuthorized(token) {
		return
	}
	closedWorld := false
	destructive := true
	server.AddTool(&mcp.Tool{
		Name:        "powermove",
		Description: "Manage your own guided task-review checkpoint. Start with an approved scope, completely enumerated frozen ordered task_ids and checkpoint. Read resumes by id. Checkpoint and advance require the latest revision. Advance requires explicit user Go and moves exactly one item. End deletes the checkpoint. Rules and approvals are records, never authorization to execute underlying tasks. Use ordinary authorized task tools for explicit task changes. Store minimal IDs, rules and verified outcomes only, never credentials or deleted task content. Keep the returned id for resume. Runs expire after 30 days (24 hours in ephemeral mode), and ephemeral runs cannot resume after restart.",
		InputSchema: powermoveSpec.schema,
		Annotations: &mcp.ToolAnnotations{DestructiveHint: &destructive, OpenWorldHint: &closedWorld},
	}, m.powermoveHandler)
}

func (m *Module) powermoveHandler(ctx context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	token := tokenFrom(humabridge.EchoContextFrom(ctx))
	if !m.powermoveAuthorized(token) {
		return invalidArgsResult("powermove", errScopeDenied), nil
	}
	var args powermoveArgs
	if err := decodeToolArgs(powermoveSpec, request.Params.Arguments, &args); err != nil {
		//nolint:nilerr // Invalid input becomes a payload-free MCP tool error.
		return invalidArgsResult("powermove", powermove.ErrInvalid), nil
	}
	result, err := m.executePowermove(ctx, token.OwnerID, args)
	if err != nil {
		return invalidArgsResult("powermove", err), nil
	}
	body, err := json.Marshal(result)
	if err != nil {
		return nil, fmt.Errorf("encode powermove response: %w", err)
	}
	return &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: string(body)}},
		StructuredContent: result,
	}, nil
}

func (m *Module) executePowermove(ctx context.Context, owner int64, args powermoveArgs) (map[string]any, error) {
	if args.Action == "start" {
		return m.startPowermove(ctx, owner, args)
	}
	// Scope and frozen queue are immutable, so an accidental restart cannot reorder a pass.
	if args.Scope != "" || args.TaskIDs != nil || args.ID == "" {
		return nil, powermove.ErrInvalid
	}
	run, err := m.powermove.Read(owner, args.ID)
	if err != nil {
		return nil, err
	}
	switch args.Action {
	case "read":
		if args.Checkpoint != nil || args.Go {
			return nil, powermove.ErrInvalid
		}
	case "checkpoint":
		if args.Checkpoint == nil || args.Go {
			return nil, powermove.ErrInvalid
		}
		run, err = m.powermove.Update(owner, args.ID, args.Revision, args.Checkpoint, false)
	case "advance":
		if !args.Go || args.Checkpoint != nil {
			return nil, powermove.ErrInvalid
		}
		run, err = m.powermove.Update(owner, args.ID, args.Revision, nil, true)
	case "end":
		if args.Go || args.Checkpoint != nil {
			return nil, powermove.ErrInvalid
		}
		err = m.powermove.End(owner, args.ID, args.Revision)
		return map[string]any{"id": args.ID, "ended": err == nil}, err
	default:
		return nil, powermove.ErrInvalid
	}
	if err != nil {
		return nil, err
	}
	return m.powermoveResponse(ctx, run), nil
}

func (m *Module) startPowermove(ctx context.Context, owner int64, args powermoveArgs) (map[string]any, error) {
	if args.Checkpoint == nil || args.Go || args.ID != "" || args.Revision != 0 || len(args.TaskIDs) > powermove.MaxTasks {
		return nil, powermove.ErrInvalid
	}
	for _, id := range args.TaskIDs {
		if _, err := m.readPowermoveTask(ctx, id); err != nil {
			return nil, fmt.Errorf("frozen queue contains an inaccessible task: %w", powermove.ErrInvalid)
		}
	}
	run, err := m.powermove.Start(owner, args.Scope, args.TaskIDs, *args.Checkpoint)
	if err != nil {
		if run != nil {
			return nil, fmt.Errorf("start could not be confirmed; read run %s before retrying: %w", run.ID, err)
		}
		return nil, err
	}
	return m.powermoveResponse(ctx, run), nil
}

func (m *Module) readPowermoveTask(ctx context.Context, id int64) (any, error) {
	args, err := json.Marshal(map[string]any{"task": id})
	if err != nil {
		return nil, err
	}
	return m.callTool(ctx, "tasks_read", args)
}

func (m *Module) powermoveResponse(ctx context.Context, run *powermove.Run) map[string]any {
	result := map[string]any{"run": run, "complete": run.Cursor == len(run.TaskIDs)}
	if run.Cursor < len(run.TaskIDs) {
		task, err := m.readPowermoveTask(ctx, run.TaskIDs[run.Cursor])
		if err != nil {
			result["current_task_status"] = "unavailable"
		} else {
			result["current_task"] = task
		}
	}
	return result
}
