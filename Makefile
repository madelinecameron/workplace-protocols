# `make verify` answers "is this change shippable": exit 0 means yes. It never
# prompts, and writes .verify/summary.md (one row per step) with each step's log
# beside it, on a failing run too. `make verify-full` adds the schema checks CI
# runs.

VERIFY_DIR ?= .verify
VERIFY_SUMMARY := $(VERIFY_DIR)/summary.md
CHECK_JSONSCHEMA := uvx --from check-jsonschema==0.38.2 check-jsonschema
MCP_SERVER_SCHEMA := https://static.modelcontextprotocol.io/schemas/2025-12-11/server.schema.json

.PHONY: verify verify-full

# $(call verify_step,name,command): run command with its output in
# .verify/<name>.log, add a summary row, and stop on failure.
define verify_step
	@start=$$(date +%s); \
	if ( $(2) ) >$(VERIFY_DIR)/$(1).log 2>&1 </dev/null; then res=pass; else res=fail; fi; \
	printf '| %s | %s | %ss |\n' '$(1)' "$$res" "$$(( $$(date +%s) - start ))" >>$(VERIFY_SUMMARY); \
	echo "$$res  $(1)"; \
	if [ "$$res" = fail ]; then \
		tail -n 60 $(VERIFY_DIR)/$(1).log; \
		echo "verify: step '$(1)' failed; log in $(VERIFY_DIR)/$(1).log, summary in $(VERIFY_SUMMARY)"; \
		exit 1; \
	fi
endef

define verify_reset
	@rm -rf $(VERIFY_DIR) && mkdir -p $(VERIFY_DIR)
	@printf '| step | result | time |\n| --- | --- | --- |\n' >$(VERIFY_SUMMARY)
endef

define verify_fast
	$(call verify_step,format,test -z "$$(gofmt -l .)" || { gofmt -l .; exit 1; })
	$(call verify_step,vet,go vet ./...)
	$(call verify_step,lint,golangci-lint run)
	$(call verify_step,test,go test ./...)
	$(call verify_step,build,go build ./...)
endef

## verify: format, vet, lint, tests and build; writes .verify/summary.md
verify:
	$(verify_reset)
	$(verify_fast)
	@echo "verify passed; summary in $(VERIFY_SUMMARY)"

## verify-full: verify plus the Python and TypeScript client tests and the protocol and MCP Registry schema checks (what CI runs)
verify-full:
	$(verify_reset)
	$(verify_fast)
	$(call verify_step,client-python,PYTHONDONTWRITEBYTECODE=1 uv run --no-project --with pyyaml python3 -m unittest discover -s clients/python -p '*_test.py')
	$(call verify_step,client-typescript,node --test clients/typescript/workplace_protocols.test.ts)
	$(call verify_step,protocol-schema,$(CHECK_JSONSCHEMA) --schemafile protocol/schema/v2/correlation.schema.json protocol/testdata/correlation.json)
	$(call verify_step,server-schema,mkdir -p $(VERIFY_DIR)/servers && yq -o=json '.toolchain.tools[] | select(.server) | .server' -I=0 examples/workplace-protocols.yaml | split -l 1 - $(VERIFY_DIR)/servers/server- && $(CHECK_JSONSCHEMA) --default-filetype json --schemafile $(MCP_SERVER_SCHEMA) $(VERIFY_DIR)/servers/server-*)
	@echo "verify-full passed; summary in $(VERIFY_SUMMARY)"
