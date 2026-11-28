# Rex Linear

Shows a Linear issue in a [Rex](https://www.superlogical.com/rex) pane.

![A Linear issue shown in a pane](docs/screenshot.png)

Press <kbd>Option</kbd>+<kbd>Cmd</kbd>+<kbd>L</kbd> in Rex. You get a list of the Linear issue IDs that appear in the pane you're in, such as `ENG-142`. Pick one, or type an ID, and the issue opens in a new pane on the right.

The pane shows the issue's title, description, status, priority, assignee, labels, project, sub-issues, related issues, links and comments. You can't edit the issue here. Press <kbd>o</kbd> to open it in Linear.

## Screenshots

It uses your Rex theme's colours. With a light theme:

![The same issue with a light theme](docs/light-theme.png)

In a narrow pane, the properties move under the title:

<img src="docs/narrow-pane.png" alt="The issue in a narrow pane" width="420">

A sub-issue links back to its parent:

![A sub-issue, with a link to its parent issue above the title](docs/sub-issue.png)

The screenshots use made-up issues from `testdata/`.

## Install

You need macOS, Go, the Xcode Command Line Tools and Rex.

```sh
git clone https://github.com/danielarbabian/rex-linear
cd rex-linear
make install
rex-linear auth
```

`make install` copies two programs, `rex-linear` and `rex-linear-render`, to `~/.local/bin`. It copies `linear.lua` to `~/.config/rex` and adds `require("linear")` to `~/.config/rex/init.lua`.

`rex-linear auth` asks for a Linear API key and saves it in your Keychain. Make the key in Linear under Settings → Security & access → Personal API keys. It only needs Read access.

## Use

In Rex:

- <kbd>Option</kbd>+<kbd>Cmd</kbd>+<kbd>L</kbd>, or **Linear: Open Issue…** in the command palette: pick an issue from the pane you're in, or type an ID.
- **Linear: My Issues…**: pick from the open issues assigned to you.

If the tab already has a Linear pane, the issue opens in that pane.

You can also run `rex-linear ENG-142` in any terminal.

## Keys

| Key | What it does |
| --- | --- |
| <kbd>j</kbd> <kbd>k</kbd>, <kbd>Space</kbd>, <kbd>g</kbd> <kbd>G</kbd>, scroll wheel | Scroll |
| <kbd>1</kbd> to <kbd>9</kbd> | Open the sub-issue or related issue with that number |
| <kbd>p</kbd> | Open the parent issue |
| <kbd>:</kbd> | Type an ID to open |
| <kbd>⌫</kbd> | Go back |
| <kbd>o</kbd> | Open in Linear |
| <kbd>y</kbd> | Copy the ID |
| <kbd>b</kbd> | Copy the git branch name |
| <kbd>r</kbd> | Reload |
| <kbd>q</kbd> | Close |

You can also click links and issues.

## Settings

Add these to `~/.config/rex/init.lua`, after `require("linear")`:

```lua
local linear = require("linear")
linear.theme = "linear"  -- Linear's colours instead of your Rex theme's
linear.ratio = 0.5       -- how much of the width the pane you were in keeps (default 0.55)
```

## How it works

`rex-linear` gets the issue from Linear's API and turns it into a web page in your Rex theme's colours. `rex-linear-render` draws that page as images with WebKit, the engine Safari uses. The pane shows the images using the terminal's image support (the Kitty graphics protocol).

If the terminal can't show images, the issue is shown as plain text. To always get plain text, set `REX_LINEAR_GRAPHICS=0`.

## Limits

- Showing the issue as a page only works on macOS.
- Links open on the computer that runs the pane.
- Only the first 100 comments are shown.

## Development

```sh
make demo      # opens a sample issue from testdata/, no API key needed
go test ./...
```

## License

MIT
