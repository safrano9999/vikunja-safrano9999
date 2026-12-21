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
	"bytes"
	"context"
	"encoding/json"
	"io"
)

func init() {
	powermoveRegistrars = append(powermoveRegistrars, func(m *Module, set *toolset) {
		actions := []powermoveAction{}
		for _, name := range []string{"list", "read", "create", "update", "delete", "default", "members", "cursor", "refresh", "include", "exclude", "reset_override", "sort", "shuffle", "set", "advance"} {
			operation := "powermoves-" + name
			control := false
			switch name {
			case "refresh", "include", "exclude", "reset_override", "sort", "shuffle", "set", "advance":
				operation, control = "powermoves-control", true
			}
			operations := []string{operation}
			if name != "list" && name != "read" && name != "delete" && name != "default" {
				operations = append(operations, "tasks-list")
			}
			actions = append(actions, powermoveAction{
				name:       name,
				operations: operations,
				handler: func(ctx context.Context, args map[string]json.RawMessage) (any, error) {
					params := map[string]json.RawMessage{}
					for _, key := range []string{"id", "page", "per_page", "q"} {
						if value, ok := args[key]; ok {
							params[key] = value
						}
					}
					if name == "delete" {
						params["version"] = args["version"]
					}
					var body io.Reader
					if control || name == "create" || name == "update" {
						fields := []string{
							"name",
							"selection",
							"version",
						}
						if control {
							fields = []string{
								"action",
								"version",
								"task_id",
								"task_ids",
								"sort_by",
								"order_by",
								"group_by",
							}
						}
						data := map[string]json.RawMessage{}
						for _, key := range fields {
							if value, ok := args[key]; ok {
								data[key] = value
							}
						}
						encoded, err := json.Marshal(data)
						if err != nil {
							return nil, err
						}
						body = bytes.NewReader(encoded)
					}
					rec, err := m.powermoveRequest(ctx, operation, params, body, "application/json")
					if err != nil {
						return nil, err
					}
					return parseResponse(rec)
				},
			})
		}
		set.addPowermoveTool("powermove_lists", "Manage personal live Powermove lists and their GO cursor. Use action=default to obtain the immutable open-task default; create custom lists for filters, views, completed/archived tasks or shuffle. Mutations require the current version. advance returns only one current task; at the end it reports Round complete and wraps to the start. Sorting preserves the current task ID, shuffled refresh appends new matches, exclusions survive refresh. No underlying task is edited.", `{
			"type":"object","additionalProperties":false,"required":["action"],
			"properties":{
				"action":{"type":"string","enum":["list","read","create","update","delete","default","members","cursor","refresh","include","exclude","reset_override","sort","shuffle","set","advance"]},
				"id":{"type":"integer","minimum":1,"description":"Powermove ID, required except for list, create and default."},
				"version":{"type":"integer","minimum":1,"description":"Current version, required for mutations except create/default."},
				"name":{"type":"string","minLength":1,"maxLength":250},
				"selection":{"type":"object","additionalProperties":false,"properties":{
					"project_id":{"type":"integer"},"view_id":{"type":"integer","minimum":0},
					"filter":{"type":"string"},"search":{"type":"string"},"timezone":{"type":"string"},
					"include_done":{"type":"boolean"},"include_archived":{"type":"boolean"},
					"sort_by":{"type":"array","items":{"type":"string"}},"order_by":{"type":"array","items":{"type":"string","enum":["asc","desc"]}},
					"group_by":{"type":"string","enum":["","project_id","priority","labels"]}
				}},
				"task_id":{"type":"integer","minimum":1},
				"task_ids":{"type":"array","minItems":1,"maxItems":1000,"items":{"type":"integer","minimum":1}},
				"sort_by":{"type":"array","items":{"type":"string"}},"order_by":{"type":"array","items":{"type":"string","enum":["asc","desc"]}},
				"group_by":{"type":"string","enum":["","project_id","priority","labels"]},
				"powermove_offset":{"type":"integer","minimum":0,"description":"Resume a list or members result with its previous next_arguments."},
				"page":{"type":"integer","minimum":1},"per_page":{"type":"integer","minimum":1},"q":{"type":"string"}
			}
		}`, actions)
	})
}
