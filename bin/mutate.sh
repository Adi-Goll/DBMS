#!/bin/bash
set -uo pipefail

# Mutation-test the root package (usage: bin/mutate.sh [mutago flags]).
#
# mutago's built-in runner tests a mutant with the mutated package's own tests only.
# Here that undercounts: the properties in _proptest/ are a module of their own and
# check what no table test does. So each mutant runs the root package's tests and the
# properties, with -race as CI runs them.
#
# mutago runs this script once per mutant, with the mutated file's path in
# MUTATE_ORIGINAL and the mutant's in MUTATE_CHANGED. go test's -overlay builds the
# mutant in place of the file, so the working tree is never edited. The exit code
# reports the result: 0 killed, 1 survived, 2 did not build.
root=$(cd "$(dirname "$0")/.." && pwd)

if [ -n "${MUTATE_ORIGINAL:-}" ]; then
    abs() { printf '%s/%s' "$(cd "$(dirname "$1")" && pwd)" "$(basename "$1")"; }
    tmp=$(mktemp -d)
    trap 'rm -rf "${tmp}"' EXIT
    printf '{"Replace":{"%s":"%s"}}' "$(abs "${MUTATE_ORIGINAL}")" "$(abs "${MUTATE_CHANGED}")" \
        >"${tmp}/overlay.json"
    run() {
        dir=$1
        shift
        go -C "${dir}" test -race -count=1 -overlay="${tmp}/overlay.json" \
            -timeout "${MUTATE_TIMEOUT:-120}s" ./... "$@" >"${tmp}/out" 2>&1
    }
    # -rapid.nofailfile: a killed mutant must not leave a reproducer in _proptest/testdata.
    if run "${root}" && run "${root}/_proptest" -rapid.nofailfile; then
        exit 1
    fi
    if grep -qE '\[(build|setup) failed\]' "${tmp}/out"; then
        exit 2
    fi
    exit 0
fi

# mutago runs in a directory of its own, where it writes its reports, and they are
# copied to the repository root afterwards. The directory is inside the repository
# because --git-diff-lines runs git diff in mutago's working directory, and the leading
# dot keeps go's ./... patterns out of it.
run_dir=$(mktemp -d "${root}/.mutate.XXXXXX")
trap 'rm -rf "${run_dir}"' EXIT
(cd "${run_dir}" && mutago --config "${root}/.mutago.yml" --exec "${root}/bin/mutate.sh" \
    --exec-timeout=120 "$@" "${root}")
status=$?

for report in "${run_dir}"/mutago-*.json "${run_dir}"/mutago-report.html; do
    if [ -e "${report}" ]; then
        cp "${report}" "${root}/"
        echo "wrote $(basename "${report}")"
    fi
done
exit "${status}"
