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

package migration

import (
	"encoding/json"
	"time"

	"src.techknowlogick.com/xormigrate"
	"xorm.io/xorm"
)

type powermoves20261115030000 struct {
	ID             int64           `xorm:"pk autoincr" json:"id" readOnly:"true" doc:"Stable Powermove identifier."`
	OwnerID        int64           `xorm:"not null index" json:"owner_id" readOnly:"true" doc:"Owner, assigned from the authenticated user."`
	DefaultOwnerID *int64          `xorm:"unique null" json:"-"`
	Name           string          `xorm:"varchar(250) not null" json:"name" minLength:"1" maxLength:"250" doc:"A name for this selection of tasks."`
	Selection      json.RawMessage `xorm:"json not null" json:"selection" doc:"Live task selection; manual overrides are applied afterwards."`
	Shuffled       bool            `xorm:"not null default false" json:"shuffled" readOnly:"true" doc:"Whether refresh preserves the stored shuffled order and appends new matches."`
	CurrentTaskID  int64           `xorm:"not null default 0" json:"current_task_id" readOnly:"true" doc:"Stable task ID at the cursor, or zero before a position is set."`
	Version        int64           `xorm:"not null default 1" json:"version" doc:"Required current version for every update, delete and control operation; stale versions return 409."`
	Created        time.Time       `xorm:"created not null" json:"created" readOnly:"true" doc:"Creation time, assigned by the server."`
	Updated        time.Time       `xorm:"updated not null" json:"updated" readOnly:"true" doc:"Time of the latest persisted change."`
}

func (powermoves20261115030000) TableName() string { return "powermoves" }

type powermoveTasks20261115030000 struct {
	PowermoveID int64  `xorm:"not null unique(powermove_task) unique(powermove_position)"`
	TaskID      int64  `xorm:"not null unique(powermove_task)"`
	Source      string `xorm:"varchar(16) not null"`
	Position    *int64 `xorm:"null unique(powermove_position)"`
}

func (powermoveTasks20261115030000) TableName() string { return "powermove_tasks" }

func init() {
	migrations = append(migrations, &xormigrate.Migration{
		ID:          "20261115030000",
		Description: "Personal Powermove definitions, versioned cursor and ordered task references",
		Migrate:     migratePowermoves20261115030000,
		Rollback: func(tx *xorm.Engine) error {
			return tx.DropTables(powermoveTasks20261115030000{}, powermoves20261115030000{})
		},
	})
}

func migratePowermoves20261115030000(tx *xorm.Engine) error {
	return tx.Sync(powermoves20261115030000{}, powermoveTasks20261115030000{}) //nolint:forbidigo // Both tables are new and rollback drops them.
}
