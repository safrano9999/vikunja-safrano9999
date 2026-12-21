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
	"cmp"
	"fmt"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"code.vikunja.io/api/pkg/user"
	"code.vikunja.io/api/pkg/web"
	"xorm.io/builder"
	"xorm.io/xorm"
)

const powermoveMemberLimit = 10000

type PowermoveControl struct {
	Action  string   `json:"action" enum:"refresh,include,exclude,reset_override,sort,shuffle,set,advance" doc:"Only Powermove state is changed; underlying tasks are never updated."`
	Version int64    `json:"version" minimum:"1" doc:"Version returned by the last read or control response."`
	TaskID  int64    `json:"task_id,omitempty" minimum:"0" doc:"Task to set as the current position; set does not enumerate the list."`
	TaskIDs []int64  `json:"task_ids,omitempty" maxItems:"1000" doc:"Task references for include, exclude or reset_override."`
	SortBy  []string `json:"sort_by,omitempty" doc:"Task sort fields for sort; clears shuffled mode."`
	OrderBy []string `json:"order_by,omitempty" doc:"asc or desc per sort field."`
	GroupBy string   `json:"group_by,omitempty" enum:",project_id,priority,labels" doc:"Primary grouping for sort; labels uses the smallest label ID."`
}

type PowermoveCursor struct {
	Powermove      *Powermove `json:"powermove" doc:"Definition and current optimistic version."`
	Task           *Task      `json:"task" doc:"Only the single task currently selected, or null if unset/unavailable."`
	NeedsPosition  bool       `json:"needs_position" doc:"The old current task is no longer a member; explicitly set a new position."`
	RoundCompleted bool       `json:"round_completed" doc:"GO reached the end and returned to the beginning of the live order."`
	Message        string     `json:"message,omitempty" doc:"Round complete at the end; otherwise a position or empty-list notice."`
}

func powermoveIDFilter(ids []int64) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatInt(id, 10)
	}
	if len(parts) == 0 {
		return "id = 0"
	}
	return "id in " + strings.Join(parts, ",")
}

func (p *Powermove) candidates(s *xorm.Session, a web.Auth, extra string, limit int, overrides bool) ([]*Task, error) {
	selection := p.Selection
	if p.IsDefault {
		selection = PowermoveSelection{}
	}
	if overrides {
		selection.ProjectID, selection.ViewID, selection.Filter, selection.Search = 0, 0, "", ""
		selection.SortBy, selection.OrderBy = nil, nil
	}
	if selection.ProjectID > 0 && !selection.IncludeArchived {
		project := &Project{ID: selection.ProjectID}
		can, _, err := project.CanRead(s, a)
		if err != nil {
			return nil, err
		}
		if !can {
			return nil, ErrGenericForbidden{}
		}
		if project.IsArchived {
			return []*Task{}, nil
		}
	}
	filter := selection.Filter
	for _, clause := range []string{extra, func() string {
		if !selection.IncludeDone {
			return "done = false"
		}
		return ""
	}()} {
		if clause == "" {
			continue
		}
		if filter != "" {
			filter = "(" + filter + ") && (" + clause + ")"
		} else {
			filter = clause
		}
	}
	if selection.Timezone == "" {
		u, err := user.GetUserByID(s, a.GetID())
		if err != nil {
			return nil, err
		}
		selection.Timezone = u.Timezone
	}
	tc := &TaskCollection{
		ProjectID:         selection.ProjectID,
		ProjectViewID:     selection.ViewID,
		Filter:            filter,
		FilterTimezone:    selection.Timezone,
		SortBy:            slices.Clone(selection.SortBy),
		OrderBy:           slices.Clone(selection.OrderBy),
		includeArchived:   selection.IncludeArchived,
		excludeArchived:   !selection.IncludeArchived,
		forceFlatTasks:    true,
		readOnlyPositions: true,
		referenceOnly:     limit != 1,
	}
	if len(tc.SortBy) == 0 && tc.ProjectViewID == 0 {
		tc.SortBy, tc.OrderBy = []string{"id"}, []string{"asc"}
	}
	result, _, _, err := tc.ReadAll(s, a, selection.Search, 1, limit)
	if err != nil {
		return nil, err
	}
	tasks, ok := result.([]*Task)
	if !ok {
		return nil, fmt.Errorf("Powermove TaskCollection returned %T", result)
	}
	return tasks, nil
}

func (p *Powermove) rows(s *xorm.Session) ([]*PowermoveTask, error) {
	rows := []*PowermoveTask{}
	err := s.Where(builder.Eq{"powermove_id": p.ID}).OrderBy("position, task_id").Find(&rows)
	return rows, err
}

func powermoveGroup(t *Task, field string) int64 {
	switch field {
	case "project_id":
		return t.ProjectID
	case "priority":
		return t.Priority
	case "labels":
		var id int64
		for _, label := range t.Labels {
			if id == 0 || label.ID < id {
				id = label.ID
			}
		}
		return id
	default:
		return 0
	}
}

func (p *Powermove) live(s *xorm.Session, a web.Auth, rows []*PowermoveTask, reshuffle bool) ([]*Task, error) {
	tasks, err := p.candidates(s, a, "", powermoveMemberLimit+1, false)
	if err != nil {
		return nil, err
	}
	if len(tasks) > powermoveMemberLimit || len(rows) > powermoveMemberLimit {
		return nil, ErrPowermove{
			Status:  http.StatusRequestEntityTooLarge,
			Message: "Powermove exceeds 10000 references; narrow its selection",
		}
	}
	include, exclude := []int64{}, map[int64]bool{}
	for _, row := range rows {
		if row.Source == "exclude" {
			exclude[row.TaskID] = true
		}
		if row.Source == "include" {
			include = append(include, row.TaskID)
		}
	}
	// Keep the filter parser and SQL parameter count bounded for explicit references.
	for chunk := range slices.Chunk(include, idChunkSize) {
		additional, err := p.candidates(s, a, powermoveIDFilter(chunk), powermoveMemberLimit+1, true)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, additional...)
	}
	byID := map[int64]*Task{}
	ordered := []*Task{}
	for _, task := range tasks {
		if byID[task.ID] != nil || exclude[task.ID] {
			continue
		}
		byID[task.ID] = task
		ordered = append(ordered, task)
	}
	if len(ordered) > powermoveMemberLimit {
		return nil, ErrPowermove{
			Status:  http.StatusRequestEntityTooLarge,
			Message: "Powermove exceeds 10000 references; narrow its selection",
		}
	}
	if p.Shuffled {
		if reshuffle {
			// The random order is not a secret or a security token.
			rand.Shuffle(len(ordered), func(i, j int) { ordered[i], ordered[j] = ordered[j], ordered[i] }) //nolint:gosec // Shuffle only randomizes the review order.
			return ordered, nil
		}
		stable := make([]*Task, 0, len(ordered))
		seen := map[int64]bool{}
		for _, row := range rows {
			if row.Position != nil && byID[row.TaskID] != nil {
				stable = append(stable, byID[row.TaskID])
				seen[row.TaskID] = true
			}
		}
		for _, task := range ordered {
			if !seen[task.ID] {
				stable = append(stable, task)
			}
		}
		return stable, nil
	}
	// Ask Vikunja to sort the final union, so manually included tasks obey the same sort fields.
	if len(include) > 0 && (p.Selection.ViewID == 0 || len(p.Selection.SortBy) > 0) && !slices.Contains(p.Selection.SortBy, "position") && !slices.Contains(p.Selection.SortBy, "bucket_id") {
		ids := make([]int64, len(ordered))
		for i, task := range ordered {
			ids[i] = task.ID
		}
		selection := p.Selection
		selection.ProjectID, selection.ViewID, selection.Filter, selection.Search = 0, 0, "", ""
		sorter := &Powermove{Selection: selection}
		ordered, err = sorter.candidates(s, a, powermoveIDFilter(ids), powermoveMemberLimit+1, false)
		if err != nil {
			return nil, err
		}
	}
	if p.Selection.GroupBy != "" {
		if p.Selection.GroupBy == "labels" {
			if err := powermoveGroupLabels(s, ordered); err != nil {
				return nil, err
			}
		}
		slices.SortStableFunc(ordered, func(a, b *Task) int {
			return cmp.Compare(powermoveGroup(a, p.Selection.GroupBy), powermoveGroup(b, p.Selection.GroupBy))
		})
	}
	return ordered, nil
}

func powermoveGroupLabels(s *xorm.Session, tasks []*Task) error {
	byID := make(map[int64]*Task, len(tasks))
	ids := make([]int64, len(tasks))
	for i, task := range tasks {
		byID[task.ID], ids[i] = task, task.ID
	}
	for chunk := range slices.Chunk(ids, idChunkSize) {
		rows := []*LabelTask{}
		if err := s.Where(builder.In("task_id", chunk)).Find(&rows); err != nil {
			return err
		}
		for _, row := range rows {
			byID[row.TaskID].Labels = append(byID[row.TaskID].Labels, &Label{ID: row.LabelID})
		}
	}
	return nil
}

func (p *Powermove) replaceRows(s *xorm.Session, tasks []*Task, previous []*PowermoveTask) error {
	if _, err := s.Where(builder.Eq{"powermove_id": p.ID}).Delete(&PowermoveTask{}); err != nil {
		return err
	}
	byID := map[int64]*PowermoveTask{}
	rows := []*PowermoveTask{}
	for _, row := range previous {
		if row.Source == "filter" {
			continue
		}
		row.Position = nil
		byID[row.TaskID] = row
		rows = append(rows, row)
	}
	for i, task := range tasks {
		row := byID[task.ID]
		if row == nil {
			row = &PowermoveTask{
				PowermoveID: p.ID,
				TaskID:      task.ID,
				Source:      "filter",
			}
			rows = append(rows, row)
		}
		position := int64(i + 1)
		row.Position = &position
	}
	for chunk := range slices.Chunk(rows, idChunkSize) {
		if _, err := s.Insert(chunk); err != nil {
			return err
		}
	}
	return nil
}

func (p *Powermove) refresh(s *xorm.Session, a web.Auth, reshuffle bool) ([]*Task, error) {
	rows, err := p.rows(s)
	if err != nil {
		return nil, err
	}
	tasks, err := p.live(s, a, rows, reshuffle)
	if err != nil {
		return nil, err
	}
	if !p.IsDefault {
		err = p.replaceRows(s, tasks, rows)
	}
	return tasks, err
}

func (p *Powermove) Members(s *xorm.Session, a web.Auth) ([]*Task, error) {
	rows, err := p.rows(s)
	if err != nil {
		return nil, err
	}
	return p.live(s, a, rows, false)
}

// matchingTask checks one ID without enumerating the current list, including manual overrides.
func (p *Powermove) matchingTask(s *xorm.Session, a web.Auth, id int64) (*Task, error) {
	if id < 1 {
		return nil, nil
	}
	task := &Task{ID: id}
	can, _, err := task.CanRead(s, a)
	if IsErrTaskDoesNotExist(err) || IsErrTaskIsInTrash(err) || IsErrProjectDoesNotExist(err) || IsErrProjectIsInTrash(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !can {
		return nil, nil
	}
	override := &PowermoveTask{}
	if !p.IsDefault {
		_, err := s.Where(builder.Eq{
			"powermove_id": p.ID,
			"task_id":      id,
		}).Get(override)
		if err != nil {
			return nil, err
		}
		if override.Source == "exclude" {
			return nil, nil
		}
	}
	tasks, err := p.candidates(s, a, "id = "+strconv.FormatInt(id, 10), 1, override.Source == "include")
	if err != nil {
		return nil, err
	}
	if len(tasks) == 0 {
		return nil, nil
	}
	return tasks[0], nil
}

func (p *Powermove) Cursor(s *xorm.Session, a web.Auth) (*PowermoveCursor, error) {
	task, err := p.matchingTask(s, a, p.CurrentTaskID)
	if err != nil {
		return nil, err
	}
	state := &PowermoveCursor{
		Powermove:     p,
		Task:          task,
		NeedsPosition: p.CurrentTaskID != 0 && task == nil,
	}
	if state.NeedsPosition {
		state.Message = "New position required"
	}
	return state, nil
}

func (p *Powermove) override(s *xorm.Session, a web.Auth, control *PowermoveControl) error {
	if len(control.TaskIDs) == 0 || len(control.TaskIDs) > 1000 {
		return InvalidFieldErrorWithMessage([]string{"task_ids"}, "Supply 1 to 1000 task IDs")
	}
	for _, id := range slices.Compact(slices.Sorted(slices.Values(control.TaskIDs))) {
		if id < 1 {
			return InvalidFieldErrorWithMessage([]string{"task_ids"}, "Task IDs must be positive")
		}
		row := &PowermoveTask{
			PowermoveID: p.ID,
			TaskID:      id,
		}
		found, err := s.Where(builder.Eq{
			"powermove_id": p.ID,
			"task_id":      id,
		}).Get(row)
		if err != nil {
			return err
		}
		if control.Action == "reset_override" {
			if found {
				// A still-matching task must keep its shuffled position when its override is removed.
				row.Source = "filter"
				if _, err := s.Where(builder.Eq{
					"powermove_id": p.ID,
					"task_id":      id,
				}).Cols("source").Update(row); err != nil {
					return err
				}
			}
			continue
		}
		// Access is checked even when a caller only supplies an ID for an exclusion.
		task := &Task{ID: id}
		can, _, err := task.CanRead(s, a)
		if err != nil {
			return err
		}
		if !can {
			return ErrGenericForbidden{}
		}
		if found && row.Source == "exclude" && control.Action == "include" {
			continue
		}
		row.Source = control.Action
		if found {
			if _, err := s.Where(builder.Eq{"powermove_id": p.ID, "task_id": id}).Cols("source").Update(row); err != nil {
				return err
			}
		} else if _, err := s.Insert(row); err != nil {
			return err
		}
	}
	return nil
}

func (p *Powermove) Control(s *xorm.Session, a web.Auth, control *PowermoveControl) (*PowermoveCursor, error) {
	if p.IsDefault && control.Action != "set" && control.Action != "advance" && control.Action != "refresh" {
		return nil, ErrPowermove{
			Status:  http.StatusForbidden,
			Message: "The default definition and order are immutable",
		}
	}
	if err := p.claim(s, control.Version); err != nil {
		return nil, err
	}
	switch control.Action {
	case "set":
		task, err := p.matchingTask(s, a, control.TaskID)
		if err != nil {
			return nil, err
		}
		if task == nil {
			return nil, ErrPowermove{
				Status:  http.StatusConflict,
				Message: "Task is not a current member; choose another position",
			}
		}
		p.CurrentTaskID = task.ID
		if err := p.save(s); err != nil {
			return nil, err
		}
		return &PowermoveCursor{
			Powermove: p,
			Task:      task,
		}, nil
	case "advance":
		return p.advance(s, a)
	case "include", "exclude", "reset_override":
		if err := p.override(s, a, control); err != nil {
			return nil, err
		}
	case "sort":
		p.Selection.SortBy, p.Selection.OrderBy, p.Selection.GroupBy = control.SortBy, control.OrderBy, control.GroupBy
		p.Shuffled = false
		if err := p.validate(); err != nil {
			return nil, err
		}
	case "shuffle":
		p.Shuffled = true
	case "refresh":
		if p.IsDefault {
			return p.Cursor(s, a)
		}
	default:
		return nil, InvalidFieldErrorWithMessage([]string{"action"}, "Unknown Powermove action")
	}
	if _, err := p.refresh(s, a, control.Action == "shuffle"); err != nil {
		return nil, err
	}
	if err := p.save(s); err != nil {
		return nil, err
	}
	return p.Cursor(s, a)
}

func (p *Powermove) advance(s *xorm.Session, a web.Auth) (*PowermoveCursor, error) {
	state, err := p.Cursor(s, a)
	if err != nil {
		return nil, err
	}
	if state.NeedsPosition {
		return state, nil
	}
	var next *Task
	if p.IsDefault {
		tasks, err := p.candidates(s, a, "id > "+strconv.FormatInt(p.CurrentTaskID, 10), 1, false)
		if err != nil {
			return nil, err
		}
		if len(tasks) == 0 && p.CurrentTaskID != 0 {
			state.RoundCompleted = true
			tasks, err = p.candidates(s, a, "", 1, false)
			if err != nil {
				return nil, err
			}
		}
		if len(tasks) > 0 {
			next = tasks[0]
		}
	} else {
		tasks, err := p.refresh(s, a, false)
		if err != nil {
			return nil, err
		}
		if len(tasks) > 0 {
			index := slices.IndexFunc(tasks, func(t *Task) bool { return t.ID == p.CurrentTaskID })
			if index+1 == len(tasks) {
				state.RoundCompleted = true
				index = -1
			}
			next = tasks[index+1]
		}
	}
	state.Task = next
	if next != nil {
		p.CurrentTaskID = next.ID
		if !p.IsDefault {
			state.Task, err = p.matchingTask(s, a, next.ID)
			if err != nil {
				return nil, err
			}
		}
	}
	if next == nil {
		state.Message = "No matching tasks"
	}
	if state.RoundCompleted {
		state.Message = "Round complete"
	}
	if err := p.save(s); err != nil {
		return nil, err
	}
	return state, nil
}
