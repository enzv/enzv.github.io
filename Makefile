GO = go
GOENV = GO111MODULE=off
BIN = gotxt
LDFLAGS = -w -s

all:
	${GOENV} ${GO} build -buildvcs=false -ldflags="${LDFLAGS}" -o ${BIN} main.go

serve:
	${GOENV} ${GO} run main.go

run:
	${GOENV} ${GO} run main.go

test:
	${GOENV} ${GO} test ./...

.PHONY: all serve run test
