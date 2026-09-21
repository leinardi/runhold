ifndef MK_LOCAL_IDLE_MEASURE_INCLUDED
MK_LOCAL_IDLE_MEASURE_INCLUDED := 1

# Local snippet (NOT part of make-common): the idle-cost measurement protocol of
# docs/engineering/health-audit.md, run by scripts/idle-measure.sh. Both targets only read.
#
#   make idle-measure IDLE_PIDS="controller=PID agent=PID dockerd=PID"   CPU windows + event census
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
idle-measure: ## Measure idle CPU of IDLE_PIDS="name=PID ..." over five 11-minute windows, each with an event census
	@"$(REPO_ROOT)/scripts/idle-measure.sh" windows

.PHONY: idle-bench
idle-bench: ## Measure what one call of each Docker endpoint Runhold uses costs dockerd (IDLE_PIDS="dockerd=PID")
	@"$(REPO_ROOT)/scripts/idle-measure.sh" bench

endif  # MK_LOCAL_IDLE_MEASURE_INCLUDED
