# On a Go 1.25 host in auto mode, select the patched compiler directly.
# Leave compatible installations and explicit developer settings alone.
SEVEN_RELEASE_GO := go$(shell cat "$(dir $(lastword $(MAKEFILE_LIST)))../.github/go-version")
ifeq ($(shell go env GOTOOLCHAIN 2>/dev/null),auto)
ifneq ($(filter go1.25.%,$(shell GOTOOLCHAIN=local go env GOVERSION 2>/dev/null)),)
export GOTOOLCHAIN := $(SEVEN_RELEASE_GO)
endif
endif
