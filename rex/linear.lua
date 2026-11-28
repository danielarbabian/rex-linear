-- Linear issues in Rex panes, shown by rex-linear.
--
--   Linear: Open Issue…  (Option-Cmd-L) lists the issues mentioned in the
--                        focused pane, newest first, or takes a typed ID.
--   Linear: My Issues…   lists the open issues assigned to you.
--
-- The issue opens in a pane beside the focused one. If that tab already has
-- a Linear pane, the issue opens there instead of in another split.
--
-- Options, set after loading the module in init.lua:
--
--   local linear = require("linear")
--   linear.theme = "linear"   -- Linear's own colours instead of your Rex theme's
--   linear.ratio = 0.5        -- the share of the split the focused pane keeps

local M = { theme = "rex", ratio = 0.55 }

local BIN = os.getenv("HOME") .. "/.local/bin/rex-linear"
local TERMINAL = "com.superlogical.terminal"
local SHELL = "com.superlogical.terminal.shell"
local LABEL = "linear"
local SCAN_BYTES = 200000 -- how much of the pane's recent output to search

local function warn(msg)
  rex.log("warn", "rex-linear: " .. msg)
end

-- The last SCAN_BYTES of the block's screen and scrollback, as plain text.
local function recent_text(block_id)
  local args = { block_id = block_id, format = "text", trim = true, unwrap = true, max_bytes = SCAN_BYTES }
  local r = rex.block.call(TERMINAL, "format", args)
  if r == nil then return "" end
  if r.id == nil or (r.total or 0) <= SCAN_BYTES then
    return r.content or ""
  end
  local tail = rex.block.call(TERMINAL, "blob_read", {
    block_id = block_id, id = r.id, offset = r.total - SCAN_BYTES, max_bytes = SCAN_BYTES,
  })
  return (tail and tail.data) or r.content or ""
end

-- Runs rex-linear with a subcommand and returns its JSON list of issues.
local function list(cmd, stdin)
  local r, err = rex.exec({ BIN, cmd }, { stdin = stdin, timeout = 15 })
  if r == nil then
    warn("can't run " .. BIN .. ": " .. tostring(err))
    return nil, "rex-linear isn't installed"
  end
  if not r.ok then
    local msg = (r.stderr or ""):gsub("^rex%-linear: ", ""):gsub("%s+$", "")
    return nil, msg
  end
  return rex.json.decode(r.stdout) or {}
end

local function to_items(issues)
  local items = {}
  for _, i in ipairs(issues) do
    items[#items + 1] = {
      id = i.id,
      title = i.id .. "  " .. i.title,
      detail = i.state,
      icon = "tag",
    }
  end
  return items
end

-- The window holding block_id, and that window's Linear pane if it has one.
local function find_linear_pane(block_id)
  local view = rex.session.view{}
  if view == nil then return nil end
  for _, w in ipairs(view.windows or {}) do
    local mine, linear = false, nil
    for _, layer in ipairs(w.layers or {}) do
      for _, b in ipairs(layer.blocks or {}) do
        if b.block_id == block_id then mine = true end
        if b.label == LABEL and b.creator_name == TERMINAL then linear = b.block_id end
      end
    end
    if mine then return linear end
  end
  return nil
end

function M.open(ctx, id)
  id = (id or ""):gsub("^%s+", ""):gsub("%s+$", "")
  if id == "" then return end

  local pane = find_linear_pane(ctx.block_id)
  if pane ~= nil then
    -- Ctrl-G opens the viewer's go-to field, cleared, so this works whatever
    -- the viewer was doing.
    local ok = rex.block.call(TERMINAL, "write", { block_id = pane, data = "\7" .. id .. "\r" })
    if ok ~= nil then
      rex.session.focus_block{ block_id = pane }
      return
    end
  end

  local _, err = rex.session.new_split{
    anchor_id = ctx.block_id,
    direction = "horizontal",
    side = "after",
    ratio = M.ratio,
    focus = true,
    layout = {
      block = {
        flavor = SHELL,
        label = LABEL,
        options = { command = { "env", "REX_LINEAR_THEME=" .. M.theme, BIN, id } },
      },
    },
  }
  if err ~= nil then error(err, 0) end
end

local function choose(ctx, title, issues, err)
  if issues == nil or #issues == 0 then
    local placeholder = "ENG-123, or an issue link"
    if err ~= nil and err ~= "" then placeholder = err .. " — type an ID" end
    return rex.ui.input{ title = title, placeholder = placeholder, confirm = "Open issue" }
  end
  local pick = rex.ui.pick{
    title = title,
    placeholder = "Filter, or type an ID such as ENG-123",
    items = to_items(issues),
    allow_other = true,
    confirm = "Open issue",
  }
  if type(pick) == "table" then pick = pick.text end
  return pick
end

rex.action{
  name = "linear_issue",
  title = "Linear: Open Issue…",
  args = { id = "string?" },
  run = function(ctx, args)
    local id = args.id
    if id == nil then
      local issues, err = list("scan", recent_text(ctx.block_id))
      id = choose(ctx, "Linear issue", issues, err)
    end
    M.open(ctx, id)
  end,
}

rex.action{
  name = "linear_mine",
  title = "Linear: My Issues…",
  run = function(ctx, args)
    local issues, err = list("mine")
    M.open(ctx, choose(ctx, "My Linear issues", issues, err))
  end,
}

rex.bind("alt+cmd+l", "linear_issue")

return M
