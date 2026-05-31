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

package agenttoken

import (
	"fmt"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

const bcryptCost = 12

// Generate creates a new raw agent token and its bcrypt hash.
// The raw token is returned exactly once and must not be stored.
func Generate() (rawToken, hash string, err error) {
	rawToken = uuid.New().String()

	hashBytes, bcryptErr := bcrypt.GenerateFromPassword([]byte(rawToken), bcryptCost)
	if bcryptErr != nil {
		return "", "", fmt.Errorf("hash agent token: %w", bcryptErr)
	}

	return rawToken, string(hashBytes), nil
}

// Verify returns true when rawToken matches storedHash.
func Verify(rawToken, storedHash string) bool {
	return bcrypt.CompareHashAndPassword([]byte(storedHash), []byte(rawToken)) == nil
}
