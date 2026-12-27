SHELL_SCRIPTS := $(shell find .github/scripts -type f -name '*.sh')
TEST_SCRIPTS  := $(shell find tests -type f -name '*.sh')
ALL_SCRIPTS   := $(SHELL_SCRIPTS) $(TEST_SCRIPTS)

.PHONY: go-check go-test go-coverage go-vulncheck go-verify \
        shell-lint shell-fmt shell-test shell-coverage shell-verify \
        docker-lint security-trivy secrets-scan \
        check test coverage verify clean

go-check:
	@test -z "$$(gofmt -s -l .)" || (echo "Unformatted files found. Run 'gofmt -s -w .' to fix them." && false)
	golangci-lint run ./...
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /dev/null ./launcher
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o /dev/null ./launcher

go-test:
	go test -v -race ./...

go-coverage:
	go test -v -race -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out

go-vulncheck:
	govulncheck ./...

go-verify: go-check go-test go-vulncheck

shell-lint:
	shellcheck --enable=all -x $(ALL_SCRIPTS)
	shfmt -d -s -i 2 $(ALL_SCRIPTS)

shell-fmt:
	shfmt -w -s -i 2 $(ALL_SCRIPTS)

shell-test:
	bashunit tests/

shell-coverage:
	rm -rf coverage
	bashunit tests/ --coverage --coverage-paths .github/scripts

shell-verify: shell-lint shell-test

docker-lint:
	hadolint Dockerfile

security-trivy:
	trivy fs --severity CRITICAL,HIGH .

secrets-scan:
	gitleaks detect --source . --no-git --no-color -v --redact

check: go-check shell-lint

test: go-test shell-test

coverage: go-coverage shell-coverage

verify: docker-lint go-verify shell-verify security-trivy secrets-scan

clean:
	rm -rf .bashunit coverage coverage-html coverage.xml clover.xml coverage.html *.out
