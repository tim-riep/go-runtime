# Builds the packages with a user interface: TRFRONTEND into
# packages/TRFRONTEND/dist/TRFRONTEND and TRFINUI with its remote apps into
# packages/TRFINUI/dist/TRFINUI; the Go part needs no Node.
#
# The tests of the kernel run in parallel; against PostgreSQL
# (RT_TEST_POSTGRES_DSN) they take about eight minutes with 4 CPUs, close
# to the default timeout of go test; test allows more. Against PostgreSQL at
# most four of them run at once unless -parallel is given, which keeps the
# connections below the default max_connections of 100.
#
# lint fails when gofmt -l lists tracked Go files and runs staticcheck at
# the version pinned here and in .github/workflows/ci.yml (see
# staticcheck.conf); check-terms searches all
# tracked files for the banned terms listed in the file named by
# RT_BANNED_TERMS_FILE, which is kept outside the repository.

STATICCHECK_VERSION = v0.8.2

.PHONY: trfrontend trfinui test fmt-check lint check-terms

trfrontend:
	cd packages/TRFRONTEND/web && npm ci && npm run build

trfinui:
	cd packages/TRFINUI/web && npm ci && npm run build

test:
	go test -timeout 30m ./...

fmt-check:
	@unformatted="$$(git ls-files -z '*.go' | xargs -0 gofmt -l)" || exit 1; if [ -n "$$unformatted" ]; then echo "these files need gofmt:" >&2; echo "$$unformatted" >&2; exit 1; fi

lint: fmt-check
	GOTOOLCHAIN=auto go run honnef.co/go/tools/cmd/staticcheck@$(STATICCHECK_VERSION) ./...

check-terms:
	scripts/check-terms.sh --all
