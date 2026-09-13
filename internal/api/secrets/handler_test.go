/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * Runhold is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
 */

package secrets_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/resourceremove/resourceremovetest"
	"github.com/leinardi/runhold/internal/api/secrets"
	"github.com/leinardi/runhold/internal/db"
)

// TestSecrets_Conformance runs the handler cases shared by every removable resource kind. Secrets live
// in the Raft store, so a removal also needs a confirmed manager.
func TestSecrets_Conformance(t *testing.T) {
	resourceremovetest.Run(t, &resourceremovetest.Kind[*secrets.Handler]{
		New:         secrets.New,
		Seed:        seedSecret,
		Resource:    "secrets",
		IDPrefix:    "sec",
		ParamKey:    "id",
		IDField:     "secretId",
		ManagerOnly: true,
	})
}

// seedSecret upserts one secret owned by resourceremovetest.AgentID.
func seedSecret(tb testing.TB, queries *db.Queries, id string, labels sql.NullString) {
	tb.Helper()

	err := queries.UpsertSecret(context.Background(), &db.UpsertSecretParams{
		SecretID:    id,
		AgentID:     sql.NullString{String: resourceremovetest.AgentID, Valid: true},
		Name:        id,
		Labels:      labels,
		CollectedAt: apitest.Now(),
	})
	if err != nil {
		tb.Fatalf("seed secret: %v", err)
	}
}
