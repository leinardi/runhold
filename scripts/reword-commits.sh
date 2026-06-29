#!/usr/bin/env bash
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

set -euo pipefail

DEFAULT_MODEL="opencode/deepseek-v4-flash-free"
PATCH_BYTES=12000
export PATCH_BYTES

FROM=""
MODEL="${OPENCODE_COMMIT_MODEL:-${DEFAULT_MODEL}}"
DRY_RUN=0
VERBOSE=0
RESUME=""

usage() {
  cat <<'EOF'
Usage: scripts/reword-commits.sh --from <hash|root> [options]
       scripts/reword-commits.sh --resume <run-id-or-path> [options]

Reword commits from the selected commit through HEAD using opencode.

Options:
  --from <hash|root>  Starting commit, inclusive. Use "root" for all commits.
  --resume <run>      Resume a cached run from .git/runhold-reword-commits/<run>
                      or from an explicit cache path.
  --model <model>     opencode model id. Default: opencode/deepseek-v4-flash-free
  --dry-run           Print proposed messages without rewriting history.
  --verbose           Print prompts and raw opencode responses.
  -h, --help          Show this help.

Environment:
  OPENCODE_COMMIT_MODEL  Overrides the default model when --model is not set.
EOF
}

log() {
  if [[ "${VERBOSE}" -eq 1 ]]; then
    printf '[reword-commits] %s\n' "$*"
  fi
}

die() {
  printf 'ERROR: %s\n' "$*" >&2
  exit 1
}

progress() {
  printf '[reword-commits] %s\n' "$*" >&2
}

while [[ "$#" -gt 0 ]]; do
  case "$1" in
    --from)
      [[ "$#" -ge 2 ]] || die '--from requires a value'
      FROM="$2"
      shift 2
      ;;
    --model)
      [[ "$#" -ge 2 ]] || die '--model requires a value'
      MODEL="$2"
      shift 2
      ;;
    --resume)
      [[ "$#" -ge 2 ]] || die '--resume requires a value'
      RESUME="$2"
      shift 2
      ;;
    --dry-run)
      DRY_RUN=1
      shift
      ;;
    --verbose)
      VERBOSE=1
      shift
      ;;
    -h | --help)
      usage
      exit 0
      ;;
    *)
      die "unknown option: $1"
      ;;
  esac
done

if [[ -n "${FROM}" && -n "${RESUME}" ]]; then
  die '--from and --resume cannot be used together'
fi

if [[ -z "${FROM}" && -z "${RESUME}" ]]; then
  die '--from <hash|root> or --resume <run-id-or-path> is required'
fi

command -v git >/dev/null 2>&1 || die 'git is required'

REPO_ROOT="$(git rev-parse --show-toplevel 2>/dev/null)" || die 'not inside a git repository'
cd "${REPO_ROOT}"

if [[ "${DRY_RUN}" -eq 0 ]]; then
  [[ -z "$(git status --porcelain)" ]] || die 'worktree must be clean before rewriting history'
fi

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "${TMP_DIR}"' EXIT
GIT_DIR="$(git rev-parse --absolute-git-dir)"
CACHE_ROOT="${GIT_DIR}/runhold-reword-commits"
RUN_ID=""
RUN_DIR=""
MESSAGE_DIR=""
MANIFEST=""
START_COMMIT=""
FILTER_REV=""
ORIGINAL_HEAD=""

read_manifest_value() {
  local key="$1"
  local file="$2"

  awk -F '\t' -v key="${key}" '$1 == key { print $2; found = 1; exit } END { exit found ? 0 : 1 }' "${file}"
}

resolve_run_dir() {
  local run="$1"

  if [[ -d "${run}" ]]; then
    printf '%s\n' "$(cd "${run}" && pwd)"
  elif [[ -d "${CACHE_ROOT}/${run}" ]]; then
    printf '%s\n' "$(cd "${CACHE_ROOT}/${run}" && pwd)"
  else
    die "could not find cached run: ${run}"
  fi
}

if [[ -n "${RESUME}" ]]; then
  RUN_DIR="$(resolve_run_dir "${RESUME}")"
  MANIFEST="${RUN_DIR}/manifest.tsv"
  [[ -f "${MANIFEST}" ]] || die "cached run is missing manifest: ${RUN_DIR}"

  RUN_ID="$(basename "${RUN_DIR}")"
  FROM="$(read_manifest_value from "${MANIFEST}")" || die 'manifest is missing from value'
  FILTER_REV="$(read_manifest_value filter_rev "${MANIFEST}")" || die 'manifest is missing filter_rev value'
  ORIGINAL_HEAD="$(read_manifest_value head "${MANIFEST}")" || die 'manifest is missing head value'
  MESSAGE_DIR="${RUN_DIR}/messages"

  [[ "$(git rev-parse HEAD)" == "${ORIGINAL_HEAD}" ]] \
    || die "current HEAD does not match cached run head (${ORIGINAL_HEAD})"
else
  ORIGINAL_HEAD="$(git rev-parse HEAD)"

  if [[ "${FROM}" == "root" ]]; then
    FILTER_REV="HEAD"
  else
    START_COMMIT="$(git rev-parse --verify "${FROM}^{commit}" 2>/dev/null)" \
      || die "could not resolve commit: ${FROM}"
    git merge-base --is-ancestor "${START_COMMIT}" HEAD \
      || die "commit is not an ancestor of HEAD: ${FROM}"

    if [[ "$(git rev-list --parents -n 1 "${START_COMMIT}" | wc -w | tr -d ' ')" -eq 1 ]]; then
      FILTER_REV="HEAD"
    else
      FILTER_REV="${START_COMMIT}^..HEAD"
    fi
  fi

  RUN_ID="$(date +%Y%m%d-%H%M%S)-$(git rev-parse --short HEAD)"
  RUN_DIR="${CACHE_ROOT}/${RUN_ID}"
  MESSAGE_DIR="${RUN_DIR}/messages"
  MANIFEST="${RUN_DIR}/manifest.tsv"

  mkdir -p "${MESSAGE_DIR}"
  {
    printf 'run_id\t%s\n' "${RUN_ID}"
    printf 'from\t%s\n' "${FROM}"
    printf 'filter_rev\t%s\n' "${FILTER_REV}"
    printf 'head\t%s\n' "${ORIGINAL_HEAD}"
    printf 'model\t%s\n' "${MODEL}"
    printf 'created_at\t%s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  } > "${MANIFEST}"
fi

mkdir -p "${MESSAGE_DIR}"

strip_claude_trailers() {
  perl -ne 'print unless /^Co-authored-by:\s*Claude\b/i'
}

normalize_response() {
  perl -0pe '
    s/\A[\s\r\n]*```(?:[A-Za-z0-9_-]+)?[ \t]*\r?\n?//;
    s/\r?\n?```[\s\r\n]*\z//;
    s/^Co-authored-by:\s*Claude\b.*\r?\n?//gmi;
    s/\A[ \t\r\n]+//;
    s/[ \t\r\n]+\z/\n/;
    s/\z/\n/ unless /\n\z/;
  '
}

message_has_body() {
  local message_file="$1"

  perl -0ne 'exit(/\A[^\n]+\n\n\S/s ? 0 : 1)' "${message_file}"
}

is_valid_message() {
  local message_file="$1"
  local title

  IFS= read -r title < "${message_file}" || return 1
  [[ "${title}" =~ ^(feat|fix|docs|test|refactor|chore|build|ci|perf|style|revert)(\([a-z0-9][a-z0-9._-]*\))?!?:[[:space:]].+ ]]
}

write_prompt() {
  local commit="$1"
  local old_message_file="$2"
  local validation_error="$3"
  local prompt_file="$4"
  local include_patch=0

  if ! message_has_body "${old_message_file}"; then
    include_patch=1
  fi

  {
    printf 'Rewrite this Git commit message for the Runhold project.\n\n'
    printf 'Output only the final commit message. Do not use markdown fences. Do not add commentary.\n\n'
    printf 'Rules:\n'
    printf -- '- Use Conventional Commits 1.0.0.\n'
    printf -- '- Title format must be: <type>(<scope>): <description> or <type>(<scope>)!: <description>.\n'
    printf -- '- Scope is required because this repo enforces conventional-pre-commit --force-scope.\n'
    printf -- '- Allowed types: feat, fix, docs, test, refactor, chore, build, ci, perf, style, revert.\n'
    printf -- '- Use a concise imperative description.\n'
    printf -- '- Preserve useful body details from the old message when they explain behavior or risk.\n'
    printf -- '- Remove ticket prefixes such as WP-123 and unrelated AI-plan references.\n'
    printf -- '- Remove any Co-Authored-By: Claude trailer.\n'
    printf -- '- Do not invent issue references or external plan names.\n\n'

    if [[ -n "${validation_error}" ]]; then
      printf 'The previous response was invalid: %s\n\n' "${validation_error}"
    fi

    printf 'Old commit message:\n---\n'
    cat "${old_message_file}"
    printf '%s\n\n' '---'

    printf 'Changed files and summary:\n---\n'
    git show --format= --stat --name-status --no-renames "${commit}"
    printf '%s\n' '---'

    if [[ "${include_patch}" -eq 1 ]]; then
      printf '\nPatch excerpt because the old message has no body:\n---\n'
      git show --format= --no-ext-diff --no-renames --unified=3 "${commit}" \
        | perl -0pe '
            BEGIN { $limit = $ENV{PATCH_BYTES} || 12000 }
            if (length($_) > $limit) {
              $_ = substr($_, 0, $limit) . "\n[patch truncated]\n";
            }
          '
      printf '%s\n' '---'
    fi
  } > "${prompt_file}"
}

generate_message() {
  local commit="$1"
  local old_message_file="${TMP_DIR}/${commit}.old"
  local prompt_file="${TMP_DIR}/${commit}.prompt"
  local response_file="${TMP_DIR}/${commit}.response"
  local response_stderr_file="${TMP_DIR}/${commit}.response.stderr"
  local normalized_file="${TMP_DIR}/${commit}.normalized"
  local validation_error=""
  local attempt
  local prompt

  command -v opencode >/dev/null 2>&1 || die 'opencode is required to generate missing messages'

  git log -1 --format=%B "${commit}" | strip_claude_trailers > "${old_message_file}"

  for attempt in 1 2; do
    write_prompt "${commit}" "${old_message_file}" "${validation_error}" "${prompt_file}"
    prompt="$(< "${prompt_file}")"

    if [[ "${VERBOSE}" -eq 1 ]]; then
      printf '\n[reword-commits] prompt for %s (attempt %s):\n%s\n' "${commit}" "${attempt}" "${prompt}"
    fi

    if ! opencode run --model "${MODEL}" --dir "${REPO_ROOT}" "${prompt}" \
      > "${response_file}" 2> "${response_stderr_file}"; then
      cat "${response_stderr_file}" >&2
      die "opencode failed for ${commit}"
    fi

    if [[ "${VERBOSE}" -eq 1 ]]; then
      if [[ -s "${response_stderr_file}" ]]; then
        printf '\n[reword-commits] opencode stderr for %s (attempt %s):\n' "${commit}" "${attempt}"
        cat "${response_stderr_file}"
        printf '\n'
      fi
      printf '\n[reword-commits] raw response for %s (attempt %s):\n' "${commit}" "${attempt}"
      cat "${response_file}"
      printf '\n'
    fi

    normalize_response < "${response_file}" > "${normalized_file}"

    if is_valid_message "${normalized_file}"; then
      cp "${normalized_file}" "${MESSAGE_DIR}/${commit}"
      return 0
    fi

    validation_error='first line must match scoped Conventional Commit syntax, e.g. fix(api): handle degraded agents'
  done

  printf 'Invalid opencode response for %s after retry:\n' "${commit}" >&2
  cat "${normalized_file}" >&2
  exit 1
}

mapfile -t COMMITS < <(git rev-list --reverse "${FILTER_REV}")
[[ "${#COMMITS[@]}" -gt 0 ]] || die 'no commits selected'
TOTAL_COMMITS="${#COMMITS[@]}"

progress "cache run: ${RUN_ID}"
progress "cache path: ${RUN_DIR}"

log "repo: ${REPO_ROOT}"
log "model: ${MODEL}"
log "selected commits: ${TOTAL_COMMITS}"

INDEX=0
CACHED_COMMITS=0
GENERATED_COMMITS=0
for commit in "${COMMITS[@]}"; do
  INDEX=$((INDEX + 1))
  SHORT_COMMIT="$(git rev-parse --short "${commit}")"
  SUBJECT="$(git log -1 --format=%s "${commit}")"
  CACHED_MESSAGE="${MESSAGE_DIR}/${commit}"

  if [[ -f "${CACHED_MESSAGE}" ]] && is_valid_message "${CACHED_MESSAGE}"; then
    CACHED_COMMITS=$((CACHED_COMMITS + 1))
    progress "[${INDEX}/${TOTAL_COMMITS}] cached message for ${SHORT_COMMIT} ${SUBJECT}"
  else
    GENERATED_COMMITS=$((GENERATED_COMMITS + 1))
    progress "[${INDEX}/${TOTAL_COMMITS}] generating message for ${SHORT_COMMIT} ${SUBJECT}"
    generate_message "${commit}"
  fi

  if [[ "${DRY_RUN}" -eq 1 ]]; then
    printf 'commit %s\n' "${commit}"
    printf 'old:\n---\n'
    git log -1 --format=%B "${commit}" | strip_claude_trailers
    printf '%s\n' '---'
    printf 'new:\n---\n'
    cat "${MESSAGE_DIR}/${commit}"
    printf '%s\n\n' '---'
  fi
done

if [[ "${DRY_RUN}" -eq 1 ]]; then
  progress "dry run complete; ${TOTAL_COMMITS} proposed messages available (${GENERATED_COMMITS} generated, ${CACHED_COMMITS} cached)"
  exit 0
fi

progress "${TOTAL_COMMITS} proposed messages available (${GENERATED_COMMITS} generated, ${CACHED_COMMITS} cached); rewriting history"

HELPER="${TMP_DIR}/msg-filter.sh"
cat > "${HELPER}" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail

message_file="${MESSAGE_DIR}/${GIT_COMMIT}"
if [[ -f "${message_file}" ]]; then
  cat "${message_file}"
else
  printf 'missing cached message for %s\n' "${GIT_COMMIT}" >&2
  exit 42
fi
EOF
chmod +x "${HELPER}"

BACKUP_BRANCH="backup/reword-commits-$(date +%Y%m%d-%H%M%S)"
git branch "${BACKUP_BRANCH}" HEAD
printf 'Created backup branch %s at original HEAD.\n' "${BACKUP_BRANCH}" >&2

FILTER_BRANCH_SQUELCH_WARNING=1 \
  MESSAGE_DIR="${MESSAGE_DIR}" \
  git filter-branch -f --msg-filter "${HELPER}" -- "${FILTER_REV}"

printf 'Reworded %s commits. Review with: git log --oneline %s\n' "${TOTAL_COMMITS}" "${BACKUP_BRANCH}..HEAD" >&2
