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

package agenttoken_test

import (
	"testing"

	"github.com/leinardi/driftlock/internal/auth/agenttoken"
)

func TestGenerate_ProducesVerifiableToken(t *testing.T) {
	rawToken, hash, err := agenttoken.Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	if rawToken == "" {
		t.Error("rawToken must not be empty")
	}

	if hash == "" {
		t.Error("hash must not be empty")
	}

	if !agenttoken.Verify(rawToken, hash) {
		t.Error("Verify returned false for a freshly generated token")
	}
}

func TestVerify_RejectsWrongToken(t *testing.T) {
	_, hash, err := agenttoken.Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}

	if agenttoken.Verify("wrong-token", hash) {
		t.Error("Verify should return false for an incorrect token")
	}
}

func TestGenerate_TokensAreUnique(t *testing.T) {
	tok1, _, err := agenttoken.Generate()
	if err != nil {
		t.Fatalf("Generate 1: %v", err)
	}

	tok2, _, err := agenttoken.Generate()
	if err != nil {
		t.Fatalf("Generate 2: %v", err)
	}

	if tok1 == tok2 {
		t.Error("consecutive tokens must be unique")
	}
}
