# Builds the packages with a user interface: TRFRONTEND into
# packages/TRFRONTEND/dist/TRFRONTEND and TRFINUI with its remote apps into
# packages/TRFINUI/dist/TRFINUI; the Go part needs no Node.
#
# The tests of the kernel run in parallel; against PostgreSQL
# (RT_TEST_POSTGRES_DSN) they take about eight minutes with 4 CPUs, close
# to the default timeout of go test; test allows more. Against PostgreSQL at
# most four of them run at once unless -parallel is given, which keeps the
# connections below the default max_connections of 100.

.PHONY: trfrontend trfinui test

trfrontend:
	cd packages/TRFRONTEND/web && npm ci && npm run build

trfinui:
	cd packages/TRFINUI/web && npm ci && npm run build

test:
	go test -timeout 30m ./...
