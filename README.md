# rex-linear

Read a Linear issue in a [Rex](https://www.superlogical.com/rex) pane, without switching to Linear.

When an agent mentions "ENG-142" partway through a thread, press <kbd>Option</kbd>+<kbd>Cmd</kbd>+<kbd>L</kbd>. Rex lists the issues mentioned in the focused pane, newest first, with their titles. Pick one, or type any ID or link, and the issue opens in a pane beside it.

![An issue in a pane: its title, description, sub-issues, links and activity, with status, priority, assignee, labels, project and related issues in a sidebar](docs/screenshot.png)

The issue is drawn as a page inside the pane, in your Rex theme's colours. It looks like Linear's issue view, with properties in a sidebar, avatars, label colours, comment threads and images. Because it's part of the pane, it moves, resizes and switches tabs with everything else.

It's for reading. To change an issue, press <kbd>o</kbd> to open it in Linear.

## Install

You need macOS, Go, the Xcode Command Line Tools and Rex.

```sh
git clone https://github.com/danielarbabian/rex-linear
cd rex-linear
make install
rex-linear auth
```

`make install` puts `rex-linear` and its page renderer in `~/.local/bin`, copies the Rex actions to `~/.config/rex/linear.lua`, adds `require("linear")` to your `init.lua` and reloads the config.

`rex-linear auth` asks for a Linear personal API key and keeps it in the macOS Keychain. Make one in Linear under Settings → Security & access → Personal API keys. It only needs **Read** access. `LINEAR_API_KEY`, when set, is used instead.

## Use

| In Rex | |
| --- | --- |
| <kbd>Option</kbd>+<kbd>Cmd</kbd>+<kbd>L</kbd>, or **Linear: Open Issue…** | Pick an issue mentioned in the focused pane, or type an ID or link |
| **Linear: My Issues…** | Pick from the open issues assigned to you |
| `rex do linear_issue id=ENG-142` | Open an issue from a script |

The issue opens in a split to the right. If the tab already has a Linear pane, the issue opens there, so issues don't pile up in splits.

From any shell:

```sh
rex-linear ENG-142
rex-linear https://linear.app/example/issue/ENG-142/retry-failed-webhook-deliveries
```

### Keys

| Key | What it does |
| --- | --- |
| <kbd>j</kbd> <kbd>k</kbd>, <kbd>Space</kbd>, <kbd>d</kbd> <kbd>u</kbd>, <kbd>g</kbd> <kbd>G</kbd>, the scroll wheel | Scroll |
| <kbd>1</kbd>–<kbd>9</kbd> | Open a sub-issue or related issue (the number is beside it) |
| Click | Follow a link, an issue, or a button in the header |
| <kbd>p</kbd> | Open the parent issue |
| <kbd>:</kbd> | Go to another issue |
| <kbd>⌫</kbd> | Back to the previous issue |
| <kbd>o</kbd> / <kbd>O</kbd> | Open in the Linear app / the browser |
| <kbd>y</kbd> / <kbd>Y</kbd> / <kbd>b</kbd> | Copy the ID / link / git branch name |
| <kbd>r</kbd> | Refresh |
| <kbd>q</kbd> | Close |

### Options

Set these in `init.lua`, after `require("linear")`:

```lua
local linear = require("linear")
linear.theme = "linear"  -- Linear's own colours instead of your Rex theme's
linear.ratio = 0.5       -- how much of the split the pane you were in keeps
```

## How it works

- **Finding issues.** The action reads the recent text of the focused pane and pipes it to `rex-linear scan`. That finds strings like `ENG-142`, or `eng-142` in branch names, keeps the ones that start with one of your workspace's team keys and looks up their titles. Team keys are cached for 12 hours.
- **Drawing the page.** `rex-linear` builds the issue's page as HTML. `rex-linear-render` lays it out with WebKit at the pane's width and cuts it into strips, each a whole number of terminal rows tall. The strips go to the terminal with the [Kitty graphics protocol](https://sw.kovidgoyal.net/kitty/graphics-protocol/) and show through Unicode placeholders, so scrolling only changes which rows of text are printed.
- **Matching the theme.** At start, `rex-linear` asks the terminal for its colours with the standard queries (OSC 10, 11 and 4, and the colour scheme report). The page takes its text, link and code colours from them and leaves its background clear, so the pane's own background, focused or not, shows through.
- **Reusing a pane.** To show another issue in an open Linear pane, the action types <kbd>Ctrl</kbd>+<kbd>G</kbd>, the ID and <kbd>Return</kbd> into it. <kbd>Ctrl</kbd>+<kbd>G</kbd> always opens the go-to field, empty.
- **Copying.** Copies use OSC 52, so they reach the clipboard of the Rex app you're using.

Without Kitty graphics, or with `REX_LINEAR_GRAPHICS=0`, the issue is shown as text instead. It should also work in other terminals that show Kitty graphics with Unicode placeholders, such as Ghostty and kitty, but it's only been tried in Rex.

## Limits

- The page renderer needs macOS. Elsewhere, issues are shown as text.
- <kbd>o</kbd> and links open on the machine that runs the pane.
- Only the first 100 comments are shown.

## Develop

```sh
make demo                        # the viewer with testdata/, no API key needed
go test ./...
rex-linear html ENG-142 > page.html   # the page on its own, to work on its design
```

`make demo` and `rex-linear html` read issues from `testdata/` when `REX_LINEAR_FIXTURES` points there.

## License

MIT
