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
	"sort"
	"strconv"
	"strings"
	"time"

	"code.vikunja.io/api/pkg/config"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const watchScanTool = "powermove_watchvikunja_scan"

type watchScanOptions struct {
	IncludeChecked bool  `json:"include_checked"`
	ProjectID      int64 `json:"project_id"`
	TaskID         int64 `json:"task_id"`
}

type watchLabel struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

type watchSourceTask struct {
	ID          int64     `json:"id"`
	Title       string    `json:"title"`
	ProjectID   int64     `json:"project_id"`
	DueDate     time.Time `json:"due_date"`
	Description string    `json:"description"`
}

type watchTask struct {
	TaskID     int64       `json:"task_id"`
	Title      string      `json:"title"`
	ProjectID  int64       `json:"project_id"`
	DueDate    time.Time   `json:"due_date"`
	URL        string      `json:"url"`
	WatchItems []watchItem `json:"watch_items"`
}

type watchItem struct {
	Index   int      `json:"index"`
	Text    string   `json:"text"`
	Checked bool     `json:"checked"`
	Emails  []string `json:"emails"`
}

func init() {
	powermoveRegistrars = append(powermoveRegistrars, func(m *Module) {
		m.addPowermoveTool(watchScanTool,
			"Read-only Watchvikunja scan: all visible unfinished tasks with a label containing watchvikunja (case-insensitive). Returns llama checklist items, their original checkbox indexes and email addresses. Checked items require include_checked=true. Tasks without matching items remain visible. Reads every API page; oversized results fail explicitly, so narrow by project_id/task_id or increase the Powermove response budget. Does not check mail or change tasks.",
			`{"type":"object","additionalProperties":false,"properties":{
				"include_checked":{"type":"boolean","default":false},
				"project_id":{"type":"integer","minimum":1},
				"task_id":{"type":"integer","minimum":1}
			}}`, []powermoveAction{{
				operations: []string{
					"labels-list",
					"tasks-list",
				},
				handler: m.watchScan,
			}})
		tool := m.index[watchScanTool]
		tool.op.Tags = []string{"watchvikunja"}
		no := false
		tool.annotations = &sdk.ToolAnnotations{
			ReadOnlyHint:    true,
			DestructiveHint: &no,
			IdempotentHint:  true,
			OpenWorldHint:   &no,
		}
	})
}

func (m *Module) watchScan(ctx context.Context, args map[string]json.RawMessage) (any, error) {
	encoded, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	var options watchScanOptions
	if err = json.Unmarshal(encoded, &options); err != nil {
		return nil, err
	}
	labels, err := m.watchLabels(ctx)
	if err != nil {
		return nil, err
	}
	tasks := []watchTask{}
	openItems := 0
	if len(labels) > 0 {
		err = watchPages(ctx, m, "tasks-list", watchTaskParams(labels, options), func(page []watchSourceTask) error {
			for _, task := range page {
				items, parseErr := watchChecklist(task.Description, options.IncludeChecked)
				if parseErr != nil {
					return fmt.Errorf("parse checklist for task %d: %w", task.ID, parseErr)
				}
				for _, item := range items {
					if !item.Checked {
						openItems++
					}
				}
				tasks = append(tasks, watchTask{
					TaskID:     task.ID,
					Title:      task.Title,
					ProjectID:  task.ProjectID,
					DueDate:    task.DueDate,
					URL:        strings.TrimRight(config.ServicePublicURL.GetString(), "/") + "/tasks/" + strconv.FormatInt(task.ID, 10),
					WatchItems: items,
				})
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	result := map[string]any{
		"scanned_at":     time.Now().UTC().Format(time.RFC3339Nano),
		"matched_labels": labels,
		"tasks":          tasks,
		"totals": map[string]int{
			"tasks":            len(tasks),
			"open_watch_items": openItems,
		},
	}
	fits, err := powermoveBudgetFits(result, m.powermoveBudgetBytes)
	if err != nil {
		return nil, err
	}
	if !fits {
		return nil, fmt.Errorf("413 Payload Too Large: complete Watchvikunja scan exceeds the Powermove response budget; narrow project_id/task_id or increase VIKUNJA_POWERMOVE_BUDGET_MAX_RESPONSE_BYTES")
	}
	return result, nil
}

func (m *Module) watchLabels(ctx context.Context) ([]watchLabel, error) {
	labels := []watchLabel{}
	err := watchPages(ctx, m, "labels-list", map[string]json.RawMessage{}, func(page []watchLabel) error {
		for _, label := range page {
			if strings.Contains(strings.ToLower(label.Title), "watchvikunja") {
				labels = append(labels, label)
			}
		}
		return nil
	})
	sort.Slice(labels, func(i, j int) bool { return labels[i].ID < labels[j].ID })
	return labels, err
}

func watchTaskParams(labels []watchLabel, options watchScanOptions) map[string]json.RawMessage {
	ids := make([]string, 0, len(labels))
	for _, label := range labels {
		ids = append(ids, strconv.FormatInt(label.ID, 10))
	}
	filter := "done = false && labels in " + strings.Join(ids, ", ")
	if options.ProjectID > 0 {
		filter += " && project_id = " + strconv.FormatInt(options.ProjectID, 10)
	}
	if options.TaskID > 0 {
		filter += " && id = " + strconv.FormatInt(options.TaskID, 10)
	}
	return map[string]json.RawMessage{
		"filter":   json.RawMessage(strconv.Quote(filter)),
		"sort_by":  json.RawMessage(`["id"]`),
		"order_by": json.RawMessage(`["asc"]`),
		"format":   json.RawMessage(`"html"`),
	}
}

// Read through the normal v2 handlers so visibility and token scope checks stay authoritative.
func watchPages[T any](ctx context.Context, m *Module, operation string, params map[string]json.RawMessage, visit func([]T) error) error {
	params["per_page"] = json.RawMessage(`50`)
	for page := 1; ; page++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		params["page"] = json.RawMessage(strconv.Itoa(page))
		rec, err := m.powermoveRequest(ctx, operation, params, nil, "")
		if err != nil {
			return err
		}
		var response struct {
			Items      []T `json:"items"`
			TotalPages int `json:"total_pages"`
		}
		if err = json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
			return fmt.Errorf("decode Watchvikunja %s page: %w", operation, err)
		}
		if err = visit(response.Items); err != nil {
			return err
		}
		if page >= response.TotalPages {
			return nil
		}
	}
}
