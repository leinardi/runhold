#
# This file is part of Runhold.
#
# Copyright (c) 2026 Roberto Leinardi
#
# Runhold is free software: you can redistribute it and/or modify
# it under the terms of the GNU General Public License as published by
# the Free Software Foundation, either version 3 of the License, or
# (at your option) any later version.
#
# Runhold is distributed in the hope that it will be useful,
# but WITHOUT ANY WARRANTY; without even the implied warranty of
# MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
# GNU General Public License for more details.
#
# You should have received a copy of the GNU General Public License
# along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
#

ifndef MK_LOCAL_SQLC_INCLUDED
MK_LOCAL_SQLC_INCLUDED := 1

# ID of the local pre-commit hook that runs sqlc generate.
SQLC_HOOK_ID ?= sqlc-generate

.PHONY: sqlc-generate
sqlc-generate: check-installed-pre-commit ## Regenerate sqlc code via pre-commit hook
	@pre-commit run $(SQLC_HOOK_ID) --all-files

endif  # MK_LOCAL_SQLC_INCLUDED
