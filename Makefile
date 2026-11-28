PREFIX ?= $(HOME)/.local
REX_CONFIG_DIR ?= $(HOME)/.config/rex

all: rex-linear rex-linear-render

rex-linear: *.go go.mod go.sum
	go build -o rex-linear .

# Draws issue pages for the terminal to show as images (macOS only).
rex-linear-render: renderer/*.swift
	swiftc -O renderer/*.swift -o rex-linear-render

# Installs the binaries and the Rex action, and loads the action from init.lua.
install: all
	mkdir -p $(PREFIX)/bin $(REX_CONFIG_DIR)
	@# install replaces the files instead of writing over them: macOS kills
	@# new runs of a binary that was changed in place while it was running.
	install -m 755 rex-linear rex-linear-render $(PREFIX)/bin/
	install -m 644 rex/linear.lua $(REX_CONFIG_DIR)/linear.lua
	@touch $(REX_CONFIG_DIR)/init.lua
	@grep -q 'require("linear")' $(REX_CONFIG_DIR)/init.lua || \
		printf '\n-- Linear issues in panes: github.com/danielarbabian/rex-linear-issue-viewer\nrequire("linear")\n' >> $(REX_CONFIG_DIR)/init.lua
	rex config reload

uninstall:
	rm -f $(PREFIX)/bin/rex-linear $(PREFIX)/bin/rex-linear-render $(REX_CONFIG_DIR)/linear.lua
	@echo 'Remove require("linear") from $(REX_CONFIG_DIR)/init.lua, then run rex config reload.'

# Shows the viewer with the issues in testdata/, without an API key.
demo: all
	REX_LINEAR_FIXTURES=$(CURDIR)/testdata ./rex-linear ENG-142

clean:
	rm -f rex-linear rex-linear-render

.PHONY: all install uninstall demo clean
