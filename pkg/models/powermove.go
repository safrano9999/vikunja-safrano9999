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
	"time"

	"code.vikunja.io/api/pkg/db"
	"code.vikunja.io/api/pkg/user"
	"code.vikunja.io/api/pkg/web"
	"xorm.io/builder"
	"xorm.io/xorm"
)

// Powermove stores references and a cursor, never copies of tasks.
type Powermove struct {
	ID              int64              `xorm:"pk autoincr" json:"id" readOnly:"true" doc:"Stable Powermove identifier."`
	OwnerID         int64              `xorm:"not null index" json:"owner_id" readOnly:"true" doc:"Owner, assigned from the authenticated user."`
	DefaultOwnerID  *int64             `xorm:"unique null" json:"-"`
	IsDefault       bool               `xorm:"-" json:"is_default" readOnly:"true" doc:"The default has immutable selection and ordering."`
	Name            string             `xorm:"varchar(250) not null" json:"name" minLength:"1" maxLength:"250" doc:"A name for this selection of tasks."`
	Selection       PowermoveSelection `xorm:"json not null" json:"selection" doc:"Live task selection; manual overrides are applied afterwards."`
	Shuffled        bool               `xorm:"not null default false" json:"shuffled" readOnly:"true" doc:"Whether refresh preserves the stored shuffled order and appends new matches."`
	CurrentTaskID   int64              `xorm:"not null default 0" json:"current_task_id" readOnly:"true" doc:"Stable task ID at the cursor, or zero before a position is set."`
	Version         int64              `xorm:"not null default 1" json:"version" doc:"Required current version for every update, delete and control operation; stale versions return 409."`
	Created         time.Time          `xorm:"created not null" json:"created" readOnly:"true" doc:"Creation time, assigned by the server."`
	Updated         time.Time          `xorm:"updated not null" json:"updated" readOnly:"true" doc:"Time of the latest persisted change."`
	loaded          *Powermove         `xorm:"-"`
	web.CRUDable    `xorm:"-" json:"-"`
	web.Permissions `xorm:"-" json:"-"`
}

type PowermoveSelection struct {
	ProjectID       int64    `json:"project_id,omitempty" doc:"Project or saved-filter pseudo-project; zero selects across accessible projects."`
	ViewID          int64    `json:"view_id,omitempty" doc:"Optional live view belonging to project_id, including its filter and position order."`
	Filter          string   `json:"filter,omitempty" doc:"Vikunja filter expression, combined with the project's or view's filter."`
	Search          string   `json:"search,omitempty" doc:"Task search using Vikunja's existing search implementation."`
	Timezone        string   `json:"timezone,omitempty" doc:"Timezone for relative date filters; defaults to the owner's timezone."`
	IncludeDone     bool     `json:"include_done" doc:"Include completed tasks in a custom Powermove."`
	IncludeArchived bool     `json:"include_archived" doc:"Include tasks from archived projects in a custom Powermove; trash is always excluded."`
	SortBy          []string `json:"sort_by,omitempty" doc:"Existing Vikunja task sort fields, in precedence order."`
	OrderBy         []string `json:"order_by,omitempty" doc:"asc or desc for each sort field."`
	GroupBy         string   `json:"group_by,omitempty" enum:",project_id,priority,labels" doc:"Optional primary grouping; labels groups by the smallest label ID, with unlabeled tasks first."`
}

type PowermoveTask struct {
	PowermoveID int64  `xorm:"not null unique(powermove_task) unique(powermove_position)"`
	TaskID      int64  `xorm:"not null unique(powermove_task)"`
	Source      string `xorm:"varchar(16) not null"`
	Position    *int64 `xorm:"null unique(powermove_position)"`
}

func (*Powermove) TableName() string     { return "powermoves" }
func (*PowermoveTask) TableName() string { return "powermove_tasks" }

type ErrPowermove struct {
	Status  int
	Message string
}

func (e ErrPowermove) Error() string { return e.Message }
func (e ErrPowermove) HTTPError() web.HTTPError {
	return web.HTTPError{
		HTTPCode: e.Status,
		Code:     18000 + e.Status,
		Message:  e.Message,
	}
}

func powermoveConflict() error {
	return ErrPowermove{
		Status:  http.StatusConflict,
		Message: "Powermove changed; read its current version before retrying",
	}
}

func (p *Powermove) normalize() { p.IsDefault = p.DefaultOwnerID != nil }

func (p *Powermove) validate() error {
	if strings.TrimSpace(p.Name) == "" || len([]rune(p.Name)) > 250 {
		return InvalidFieldErrorWithMessage([]string{"name"}, "Name must contain 1 to 250 characters")
	}
	if p.Selection.ViewID != 0 && p.Selection.ProjectID == 0 {
		return InvalidFieldErrorWithMessage([]string{"selection"}, "view_id requires project_id")
	}
	switch p.Selection.GroupBy {
	case "", "project_id", "priority", "labels":
	default:
		return InvalidFieldErrorWithMessage([]string{"group_by"}, "Unknown grouping")
	}
	for _, order := range p.Selection.OrderBy {
		if order != "asc" && order != "desc" {
			return InvalidFieldErrorWithMessage([]string{"order_by"}, "Order must be asc or desc")
		}
	}
	return nil
}

func (p *Powermove) Create(s *xorm.Session, a web.Auth) error {
	if err := p.validate(); err != nil {
		return err
	}
	p.ID, p.OwnerID, p.Version = 0, a.GetID(), 1
	p.DefaultOwnerID, p.IsDefault, p.Shuffled, p.CurrentTaskID = nil, false, false, 0
	p.Created, p.Updated = time.Time{}, time.Time{}
	if _, err := s.Insert(p); err != nil {
		return err
	}
	_, err := p.refresh(s, a, false)
	return err
}

// DefaultPowermove is explicitly created by an authenticated control call, never by a read.
func DefaultPowermove(s *xorm.Session, a web.Auth) (*Powermove, error) {
	if _, ok := a.(*user.User); !ok {
		return nil, ErrGenericForbidden{}
	}
	p := &Powermove{}
	found, err := s.Where(builder.Eq{"default_owner_id": a.GetID()}).Get(p)
	if err != nil {
		return nil, err
	}
	if !found {
		owner := a.GetID()
		p = &Powermove{
			Name:           "Standard",
			OwnerID:        owner,
			DefaultOwnerID: &owner,
			Version:        1,
		}
		if _, err := s.Insert(p); err != nil {
			if db.IsUniqueConstraintError(err, "default_owner_id") {
				return nil, powermoveConflict()
			}
			return nil, err
		}
	}
	p.normalize()
	return p, nil
}

func (p *Powermove) ReadOne(_ *xorm.Session, _ web.Auth) error {
	*p = *p.loaded
	p.loaded = nil
	return nil
}

func (p *Powermove) ReadAll(s *xorm.Session, a web.Auth, search string, page, perPage int) (any, int, int64, error) {
	if _, ok := a.(*user.User); !ok {
		return nil, 0, 0, ErrGenericForbidden{}
	}
	cond := builder.And(builder.Eq{"owner_id": a.GetID()})
	if search != "" {
		cond = cond.And(db.ILIKE("name", search))
	}
	total, err := s.Where(cond).Count(&Powermove{})
	if err != nil {
		return nil, 0, 0, err
	}
	limit, start := getLimitFromPageIndex(page, perPage)
	items := []*Powermove{}
	err = s.Where(cond).OrderBy("id").Limit(limit, start).Find(&items)
	for _, item := range items {
		item.normalize()
	}
	return items, len(items), total, err
}

// claim serializes writers before membership is replaced, without a process-local lock.
func (p *Powermove) claim(s *xorm.Session, version int64) error {
	if version < 1 || version != p.Version {
		return powermoveConflict()
	}
	next := version + 1
	n, err := s.Where(builder.Eq{
		"id":       p.ID,
		"owner_id": p.OwnerID,
		"version":  version,
	}).Cols("version").Update(&Powermove{Version: next})
	if err != nil {
		return err
	}
	if n != 1 {
		return powermoveConflict()
	}
	p.Version = next
	return nil
}

func (p *Powermove) Update(s *xorm.Session, a web.Auth) error {
	if err := p.validate(); err != nil {
		return err
	}
	stored := p.loaded
	if stored.IsDefault {
		return ErrPowermove{
			Status:  http.StatusForbidden,
			Message: "The default definition cannot be changed",
		}
	}
	if err := stored.claim(s, p.Version); err != nil {
		return err
	}
	stored.Name, stored.Selection = p.Name, p.Selection
	if _, err := stored.refresh(s, a, false); err != nil {
		return err
	}
	if err := stored.save(s); err != nil {
		return err
	}
	*p = *stored
	return nil
}

func (p *Powermove) Delete(s *xorm.Session, _ web.Auth) error {
	stored := p.loaded
	if stored.IsDefault {
		return ErrPowermove{
			Status:  http.StatusForbidden,
			Message: "The default cannot be deleted",
		}
	}
	if err := stored.claim(s, p.Version); err != nil {
		return err
	}
	if _, err := s.Where(builder.Eq{"powermove_id": p.ID}).Delete(&PowermoveTask{}); err != nil {
		return err
	}
	_, err := s.ID(p.ID).Delete(&Powermove{})
	return err
}

func (p *Powermove) save(s *xorm.Session) error {
	_, err := s.ID(p.ID).Cols("name", "selection", "shuffled", "current_task_id").Update(p)
	if err != nil {
		return fmt.Errorf("save Powermove: %w", err)
	}
	return nil
}
