/*
 * This file is part of DriftLock.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * DriftLock is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * DriftLock is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with DriftLock.  If not, see <http://www.gnu.org/licenses/>.
 */

package db

import (
	"database/sql"
	"time"
)

// Agent mirrors a row in the agents table.
type Agent struct {
	AgentID       string
	TokenHash     string
	Hostname      string
	OS            string
	Arch          string
	EngineVersion string
	SwarmRole     string
	Status        string
	EnrolledAt    time.Time
	LastSeenAt    sql.NullTime
	LastError     sql.NullString
}

// Node mirrors a row in the nodes table.
type Node struct {
	ID              int64
	NodeID          string
	AgentID         sql.NullString
	Hostname        string
	Role            string
	Availability    string
	Status          string
	ManagerStatus   sql.NullString
	EngineVersion   string
	OS              string
	Arch            string
	Addr            sql.NullString
	Labels          sql.NullString
	CPUCount        sql.NullInt64
	MemBytes        sql.NullInt64
	LastSeenAt      sql.NullString
	LastPruneAt     sql.NullString
	LastPruneResult sql.NullString
}

// AuditEvent mirrors a row in the audit_events table.
type AuditEvent struct {
	ID           int64
	OperationID  string
	Trigger      string
	Actor        string
	TargetType   string
	TargetID     string
	TargetName   sql.NullString
	NodeID       sql.NullString
	Action       string
	PrevState    sql.NullString
	Result       string
	ErrorDetails sql.NullString
	StartedAt    time.Time
	EndedAt      sql.NullTime
}
