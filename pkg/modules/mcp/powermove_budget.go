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
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"strconv"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const powermoveBudgetOffset = "powermove_offset"

func powermoveBudgetLimit() int {
	limit, err := strconv.Atoi(os.Getenv("VIKUNJA_POWERMOVE_BUDGET_MAX_RESPONSE_BYTES"))
	if err != nil || limit <= 0 {
		return 20480
	}
	return limit
}

func powermoveBudgetTaskFields(operation string) fieldTree {
	switch operation {
	case "tasks-list", "project-tasks-list", "project-view-tasks-list":
		return parseFields([]string{
			"id",
			"title",
			"done",
			"project_id",
			"due_date",
			"labels.title",
			"link",
		})
	default:
		return nil
	}
}

func powermoveResult(result any) (*mcp.CallToolResult, error) {
	body, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	response := &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(body)}}}
	if _, isObject := result.(map[string]any); isObject {
		response.StructuredContent = result
	}
	return response, nil
}

func powermoveBudgetFits(result any, limit int) (bool, error) {
	response, err := powermoveResult(result)
	if err != nil {
		return false, err
	}
	encoded, err := json.Marshal(response)
	// Leave room for the JSON-RPC envelope and gateway-added metadata.
	return len(encoded)+256 <= limit, err
}

func (m *Module) powermoveBudgetResponse(raw json.RawMessage, result any) (any, error) {
	envelope, ok := result.(map[string]any)
	if !ok {
		return result, nil
	}
	items, ok := envelope["items"].([]any)
	if envelope["items"] == nil {
		_, ok = envelope["total_pages"]
	}
	if !ok {
		return result, nil
	}
	args := map[string]json.RawMessage{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &args); err != nil {
			return nil, err
		}
	}
	var offset int
	if value, exists := args[powermoveBudgetOffset]; exists {
		if err := json.Unmarshal(value, &offset); err != nil || offset < 0 || offset > len(items) {
			return nil, fmt.Errorf("400 Bad Request: invalid powermove_offset for this page")
		}
	}
	limit := m.powermoveBudgetBytes
	if limit <= 0 {
		limit = powermoveBudgetLimit()
	}
	out := maps.Clone(envelope)
	returned := []any{}
	// Share listings keep their Web UI links in a parallel array.
	links, hasLinks := envelope["web_links"].([]any)
	setContinuation := func(count int) {
		out["items"] = returned[:count]
		if hasLinks && len(links) == len(items) {
			out["web_links"] = links[offset : offset+count]
		}
		out["returned_count"] = count
		nextOffset := offset + count
		out["truncated"] = nextOffset < len(items)
		page := powermoveBudgetPage(envelope["page"], 1)
		totalPages := powermoveBudgetPage(envelope["total_pages"], page)
		out["next_page"] = nil
		out["next_arguments"] = nil
		if nextOffset == len(items) && page >= totalPages {
			return
		}
		next := maps.Clone(args)
		if nextOffset == len(items) {
			page++
			nextOffset = 0
		}
		next["page"] = json.RawMessage(strconv.Itoa(page))
		next[powermoveBudgetOffset] = json.RawMessage(strconv.Itoa(nextOffset))
		if perPage, exists := envelope["per_page"]; exists {
			next["per_page"] = json.RawMessage(strconv.Itoa(powermoveBudgetPage(perPage, 50)))
		}
		out["next_page"] = page
		out["next_arguments"] = next
	}
	setContinuation(0)
	for _, item := range items[offset:] {
		returned = append(returned, item)
		setContinuation(len(returned))
		fits, err := powermoveBudgetFits(out, limit)
		if err != nil {
			return nil, err
		}
		if !fits {
			returned = returned[:len(returned)-1]
			setContinuation(len(returned))
			break
		}
	}
	fits, err := powermoveBudgetFits(out, limit)
	if err != nil {
		return nil, err
	}
	if !fits || (len(returned) == 0 && offset < len(items)) {
		return nil, fmt.Errorf("413 Payload Too Large: one complete item or pagination metadata exceeds the powermove_budget limit of %d bytes; request fewer fields or read the item individually", limit)
	}
	return out, nil
}

func powermoveBudgetPage(value any, fallback int) int {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fallback
	}
	var number int
	if json.Unmarshal(encoded, &number) != nil || number < 1 {
		return fallback
	}
	return number
}

func powermoveBudgetSchema(props map[string]*jsonschema.Schema, proj projection) {
	if proj == projectItems {
		props[powermoveBudgetOffset] = &jsonschema.Schema{
			Type:        "integer",
			Minimum:     new(float64),
			Description: "Resume inside the current API page using next_arguments from the previous result.",
		}
	}
}
