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

	"code.vikunja.io/api/pkg/models"
	"code.vikunja.io/api/pkg/modules/auth"
	"code.vikunja.io/api/pkg/web/handler"
)

func init() {
	powermoveRegistrars = append(powermoveRegistrars, func(_ *Module, set *toolset) {
		set.addPowermoveTool("powermove_scalpel", "Replace exact text in a task's HTML description. Checks expected_count (default 1) while holding the normal task locks, preserves other fields, and emits the normal task-updated event. dry_run returns the proposed description and before/after diff without saving. Requires task read and update scopes.", `{
			"type":"object","additionalProperties":false,"required":["task","find","replace"],
			"properties":{
				"task":{"type":"integer","minimum":1},
				"find":{"type":"string","minLength":1},
				"replace":{"type":"string"},
				"expected_count":{"type":"integer","minimum":1,"default":1},
				"dry_run":{"type":"boolean","default":false}
			}
		}`, []powermoveAction{{
			operations: []string{
				"tasks-read",
				"tasks-update",
			},
			handler: powermoveScalpel,
		}})
	})
}

func powermoveScalpel(ctx context.Context, args map[string]json.RawMessage) (any, error) {
	input := struct {
		Task          int64  `json:"task"`
		Find          string `json:"find"`
		Replace       string `json:"replace"`
		ExpectedCount int    `json:"expected_count"`
		DryRun        bool   `json:"dry_run"`
	}{ExpectedCount: 1}
	encoded, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(encoded, &input); err != nil {
		return nil, err
	}
	caller, err := auth.GetAuthFromContext(ctx)
	if err != nil {
		return nil, powermoveDomainError(err)
	}
	patch := &models.PowermoveDescriptionPatch{

		Task: models.Task{ID: input.Task},

		Find: input.Find,

		Replace: input.Replace,

		ExpectedCount: input.ExpectedCount,

		DryRun: input.DryRun,
	}
	if err := handler.DoUpdate(ctx, patch, caller); err != nil {
		return nil, powermoveDomainError(err)
	}
	result := map[string]any{

		"task": input.Task,

		"description": patch.Description,

		"replacements": patch.Replacements,

		"dry_run": input.DryRun,
	}
	if input.DryRun {
		result["diff"] = map[string]string{
			"before": patch.Before,
			"after":  patch.Description,
		}
	}
	return result, nil
}
