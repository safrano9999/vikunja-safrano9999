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

package models

import (
	"fmt"
	"net/http"
	"strings"

	"code.vikunja.io/api/pkg/web"
	"xorm.io/xorm"
)

type PowermoveDescriptionPatch struct {
	Task
	Find          string `xorm:"-" json:"-"`
	Replace       string `xorm:"-" json:"-"`
	ExpectedCount int    `xorm:"-" json:"-"`
	DryRun        bool   `xorm:"-" json:"-"`
	Before        string `xorm:"-" json:"-"`
	Replacements  int    `xorm:"-" json:"-"`
}

type PowermoveMatchConflict struct {
	Expected int
	Actual   int
}

func (e PowermoveMatchConflict) Error() string {
	return fmt.Sprintf("powermove_scalpel expected %d exact matches, found %d", e.Expected, e.Actual)
}

func (e PowermoveMatchConflict) HTTPError() web.HTTPError {
	return web.HTTPError{
		HTTPCode: http.StatusConflict,
		Message:  e.Error(),
	}
}

func (p *PowermoveDescriptionPatch) Update(s *xorm.Session, a web.Auth) error {
	if p.Find == "" || p.ExpectedCount < 1 {
		return InvalidFieldError([]string{
			"find",
			"expected_count",
		})
	}
	// Use the normal task/view lock order and recheck write access after locking.
	tasks, views, err := lockViewsAndTasksForWrite(s, a, []int64{p.ID})
	if err != nil {
		return err
	}
	original := tasks[p.ID]
	p.Before = original.Description
	p.Replacements = strings.Count(p.Before, p.Find)
	if p.Replacements != p.ExpectedCount {
		return PowermoveMatchConflict{
			Expected: p.ExpectedCount,
			Actual:   p.Replacements,
		}
	}
	p.Task = original
	p.Description = strings.ReplaceAll(p.Before, p.Find, p.Replace)
	if p.DryRun {
		return nil
	}
	return p.updateSingleTaskInViews(s, a, []string{"description"}, original, views, nil)
}
