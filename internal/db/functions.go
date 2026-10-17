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

package db

import (
	"database/sql/driver"
	"fmt"
	"sync"

	"modernc.org/sqlite"

	"github.com/leinardi/runhold/internal/redact"
)

// redactSQLFunction is the SQL name of redact.Credentials, for a query that must read
// stored text as the API shows it rather than as it was stored.
const redactSQLFunction = "runhold_redact_credentials"

// registerFunctions makes this package's SQL functions available to every connection the driver
// opens afterwards. The driver's registry is process-wide and refuses a second registration of a
// name, so it runs once, before the first connection.
var registerFunctions = sync.OnceValue(func() error {
	err := sqlite.RegisterDeterministicScalarFunction(
		redactSQLFunction,
		1,
		redactCredentialsSQL,
	)
	if err != nil {
		return fmt.Errorf("register %s: %w", redactSQLFunction, err)
	}

	return nil
})

// redactCredentialsSQL applies redact.Credentials to a text value. NULL stays NULL, and a value
// that is not text is returned unchanged: only text can carry the credential the function removes.
func redactCredentialsSQL(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
	switch value := args[0].(type) {
	case string:
		return redact.Credentials(value), nil
	case []byte:
		return redact.Credentials(string(value)), nil
	default:
		return value, nil
	}
}
