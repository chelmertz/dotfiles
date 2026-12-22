# Slow checks, run weekly by .github/workflows/claude-review-slow-tests.yml
# instead of on every build. One worker keeps a local mutation run's memory
# bounded; CI passes WORKERS=4 to use the runner's four cores.
# The thresholds are in .gremlins.yaml: gremlins v0.6.0 ignores them as flags.
# -count=1: gremlins times each mutant against how long the coverage run
# took, and a cached test result makes that ~0, so every mutant times out.
WORKERS ?= 1

mutate:
	GOFLAGS=-count=1 CGO_ENABLED=0 go run github.com/go-gremlins/gremlins/cmd/gremlins@v0.6.0 unleash --workers $(WORKERS) .

# Mutation on the lines changed since BASE only, for every push (see
# claude-review-lint.yml). gremlins v0.6.0 reads `git diff` itself and gets
# it wrong unless git is told: the global config may send diffs through an
# external tool, paths must be relative to this module, and a hunk with
# context loses its later added lines. It fails any threshold on a run with
# nothing to test, so .gremlins-diff.yaml sets none and any LIVED fails.
# An empty diff means "everything changed" to it, so a range without Go code
# stops before it starts.
BASE ?= HEAD~1

mutate-diff: SHELL := bash
mutate-diff:
	set -eo pipefail; \
	changed=$$(git diff --name-only --merge-base $(BASE) -- '*.go' ':!*_test.go'); \
	if [ -z "$$changed" ]; then echo "No Go code changed since $(BASE)"; exit 0; fi; \
	log=$$(mktemp); \
	GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_COUNT=2 \
	GIT_CONFIG_KEY_0=diff.relative GIT_CONFIG_VALUE_0=true \
	GIT_CONFIG_KEY_1=diff.context GIT_CONFIG_VALUE_1=0 \
	GOFLAGS=-count=1 CGO_ENABLED=0 go run github.com/go-gremlins/gremlins/cmd/gremlins@v0.6.0 \
		unleash --config .gremlins-diff.yaml --workers $(WORKERS) --diff $(BASE) . | tee $$log; \
	! grep -q ' LIVED ' $$log

# The property tests with 10000 cases each instead of rapid's default 100.
# The two history generators take about 50 ms a case, so together they run
# past go test's default 10 min timeout.
props-long:
	CGO_ENABLED=0 go test -timeout 45m -run Prop . -args -rapid.checks=10000

.PHONY: mutate mutate-diff props-long
