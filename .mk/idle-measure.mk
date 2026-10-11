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

ifndef MK_LOCAL_IDLE_MEASURE_INCLUDED
MK_LOCAL_IDLE_MEASURE_INCLUDED := 1

# Local snippet (NOT part of make-common): the idle-cost measurement protocol of
# docs/engineering/health-audit.md, run by scripts/idle-measure.sh. Both targets only read.
#
#   make idle-measure IDLE_PIDS="controller=PID agent=PID dockerd=PID"   CPU and memory windows + event census
#   make idle-bench   IDLE_PIDS="dockerd=PID"                            dockerd cost per API call
#
# The caller resolves the PIDs (ps -eo pid,comm,args); nothing here guesses which process is which.
# WINDOWS, WINDOW_S, WARMUP_S, BATCHES and the BENCH_*_CALLS sizes are read by the script from the
# environment; see its header.

IDLE_PIDS ?=

# Handed to the script through the environment, never as recipe text, and only for these goals.
ifneq ($(filter idle-measure idle-bench,$(MAKECMDGOALS)),)
export IDLE_PIDS
endif

.PHONY: idle-measure
idle-measure: ## Measure idle CPU and memory of IDLE_PIDS="name=PID ..." over five 11-minute windows, each with an event census
	@"$(REPO_ROOT)/scripts/idle-measure.sh" windows

.PHONY: idle-bench
idle-bench: ## Measure what one call of each Docker endpoint Runhold uses costs dockerd (IDLE_PIDS="dockerd=PID")
	@"$(REPO_ROOT)/scripts/idle-measure.sh" bench

endif  # MK_LOCAL_IDLE_MEASURE_INCLUDED
