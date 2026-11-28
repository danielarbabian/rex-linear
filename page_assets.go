package main

// The page's styles. Colours follow Linear's: quiet greys, one indigo accent,
// hairline borders. --bg is the pane's own background so the page sits in it.
const pageCSS = `
/* Five base colours; everything else is mixed from them. They come from the
   terminal's theme (see termcolors.go), or from Linear's own look. */
:root {
  --bg: #0f1011; --fg: #e3e4e8; --accent: #5e6ad2; --link: #8b95ee; --code: #e6a3a3;
  --fg2: color-mix(in srgb, var(--fg) 70%, var(--bg));
  --fg3: color-mix(in srgb, var(--fg) 50%, var(--bg));
  --fg4: color-mix(in srgb, var(--fg) 30%, var(--bg));
  --line: color-mix(in srgb, var(--fg) 9%, transparent);
  --line2: color-mix(in srgb, var(--fg) 15%, transparent);
  --surface: color-mix(in srgb, var(--fg) 3%, transparent);
  --surface2: color-mix(in srgb, var(--fg) 6.5%, transparent);
  --hover: color-mix(in srgb, var(--fg) 5.5%, transparent);
  --code-bg: color-mix(in srgb, var(--fg) 7%, transparent);
  --raised: color-mix(in srgb, var(--fg) 9%, var(--bg));
  --shadow: 0 8px 28px rgba(0,0,0,.45);
}
html.light { --bg: #fcfcfd; --fg: #1f2023; --accent: #5e6ad2; --link: #4f5bcc; --code: #b3404a; --shadow: 0 8px 28px rgba(0,0,0,.14); }
html.light { --raised: #fff; }
* { box-sizing: border-box; }
html { background: var(--bg); color: var(--fg); -webkit-font-smoothing: antialiased; }
html.clear { background: transparent; }
body {
  margin: 0; font: 13px/1.5 "Inter Variable", Inter, -apple-system, BlinkMacSystemFont, "SF Pro Text", system-ui, sans-serif;
  font-feature-settings: "cv11", "ss01"; letter-spacing: -.003em; padding-bottom: 16px;
}
a { color: inherit; text-decoration: none; }
b { font-weight: 560; }
.muted { color: var(--fg3); }
.faint { color: var(--fg4); }
svg { flex: none; display: block; }

/* top bar */
.bar {
  height: 44px; display: flex; align-items: center; gap: 12px;
  padding: 0 14px 0 20px; border-bottom: 1px solid var(--line);
}
.crumbs { display: flex; align-items: center; gap: 6px; min-width: 0; color: var(--fg2); white-space: nowrap; }
.crumb { display: flex; align-items: center; gap: 7px; overflow: hidden; text-overflow: ellipsis; min-width: 0; }
.crumb:first-child { flex: none; }
.crumb-id { color: var(--fg); font-weight: 500; flex: none; }
.sep { color: var(--fg4); }
.team-icon {
  width: 16px; height: 16px; border-radius: 4px; display: grid; place-items: center; flex: none;
  font-size: 9.5px; font-weight: 650; color: #fff;
}
.actions { margin-left: auto; display: flex; align-items: center; gap: 4px; flex: none; }
.updated { color: var(--fg3); margin-right: 8px; }
.btn {
  height: 26px; min-width: 26px; padding: 0 6px; border-radius: 6px; display: grid; place-items: center;
  color: var(--fg2); border: 1px solid transparent; transition: background .12s, color .12s;
}
.btn:hover { background: var(--hover); color: var(--fg); }
.btn.primary { padding: 0 10px; border-color: var(--line2); color: var(--fg); font-weight: 500; }

/* layout: main column, properties sidebar on the right */
.page {
  display: grid; grid-template-columns: minmax(0, 1fr) 250px; column-gap: 40px;
  grid-template-areas: "title side" "main side"; grid-template-rows: auto 1fr;
  max-width: 1080px; margin: 0 auto; padding: 34px 32px 0 44px;
}
.title-area { grid-area: title; }
main { grid-area: main; min-width: 0; }
.side { grid-area: side; align-self: start; padding-top: 4px; }
h1 { font-size: 23px; line-height: 1.3; font-weight: 600; letter-spacing: -.017em; margin: 0 0 18px; text-wrap: pretty; }
.parent { display: inline-flex; align-items: center; gap: 6px; color: var(--fg2); margin-bottom: 12px; border-radius: 6px; padding: 2px 6px 2px 4px; margin-left: -4px; }
.parent:hover { background: var(--hover); }
.empty { color: var(--fg3); font-style: italic; }

.side section { margin-bottom: 26px; }
.side h3 { font-size: 12px; font-weight: 500; color: var(--fg3); margin: 0 0 8px; }
.prop { display: flex; align-items: center; gap: 9px; height: 30px; padding: 0 8px; margin: 0 -8px; border-radius: 6px; color: var(--fg); }
.prop.muted { color: var(--fg3); }
.prop-icon { width: 18px; display: grid; place-items: center; color: var(--fg2); flex: none; }
.labels { display: flex; flex-wrap: wrap; gap: 6px; }
.label {
  display: inline-flex; align-items: center; gap: 6px; height: 24px; padding: 0 9px 0 8px;
  border: 1px solid var(--line2); border-radius: 999px; font-size: 12px; color: var(--fg);
}
.label i { width: 8px; height: 8px; border-radius: 50%; }
.rel-kind { font-size: 12px; color: var(--fg3); margin: 8px 0 2px; }

/* narrow panes: properties become a strip under the title */
@media (max-width: 760px) {
  .page { grid-template-columns: minmax(0, 1fr); grid-template-areas: "title" "side" "main"; padding: 26px 22px 0; }
  .side { position: static; display: flex; flex-wrap: wrap; gap: 4px 18px; margin-bottom: 22px; padding: 0 0 16px; border-bottom: 1px solid var(--line); }
  .side section { margin: 0; display: flex; flex-wrap: wrap; align-items: center; gap: 4px 14px; }
  .side section:last-child { flex-basis: 100%; display: block; }
  .side h3 { display: none; }
  .side section:last-child h3 { display: block; margin-top: 10px; }
  .prop { margin: 0; padding: 0; height: 26px; }
  .updated { display: none; }
  .wide-only { display: none !important; }
  .narrow-only { display: block !important; }
  h1 { font-size: 20px; }
}
@media (max-width: 520px) { .btn.primary { display: none; } }

/* rows: sub-issues, related issues, links */
.row {
  display: flex; align-items: center; gap: 9px; height: 32px; padding: 0 8px; margin: 0 -8px;
  border-radius: 6px; color: var(--fg); min-width: 0;
}
.row:hover { background: var(--hover); }
.row-title { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; min-width: 0; }
.row-sub { color: var(--fg3); margin-left: auto; white-space: nowrap; padding-left: 12px; }
.ref-id { color: var(--fg3); font-variant-numeric: tabular-nums; flex: none; }
kbd {
  font: 500 10.5px/1 ui-monospace, "SF Mono", Menlo, monospace; color: var(--fg2);
  min-width: 17px; height: 17px; padding: 0 4px; border-radius: 4px; display: inline-grid; place-items: center;
  background: var(--surface2); border: 1px solid var(--line); flex: none;
}
.row kbd.jump { order: -1; margin-right: -2px; }
.narrow-only { display: none; }

.block { margin-top: 34px; }
h2 { font-size: 14px; font-weight: 600; margin: 0 0 10px; display: flex; align-items: center; gap: 8px; }
.count { color: var(--fg3); font-weight: 450; font-size: 12.5px; }

/* description and comments */
.prose { font-size: 14.5px; line-height: 1.62; color: var(--fg); overflow-wrap: anywhere; }
.prose > :first-child { margin-top: 0; }
.prose > :last-child { margin-bottom: 0; }
.prose p { margin: 0 0 .85em; }
.prose h1, .prose h2, .prose h3, .prose h4 { font-weight: 600; letter-spacing: -.01em; margin: 1.5em 0 .5em; line-height: 1.35; display: block; }
.prose h1 { font-size: 19px; } .prose h2 { font-size: 17px; } .prose h3 { font-size: 15.5px; } .prose h4 { font-size: 14.5px; }
.prose ul, .prose ol { margin: 0 0 .9em; padding-left: 1.35em; }
.prose li { margin: .22em 0; padding-left: .15em; }
.prose li::marker { color: var(--fg3); }
.prose li > p { margin: 0; }
.prose input[type=checkbox] { margin: 0 .45em 0 -1.2em; accent-color: var(--accent); }
.prose a { color: var(--link); }
.prose a:hover { text-decoration: underline; text-underline-offset: 2px; }
.prose a.ref {
  color: var(--fg); background: var(--surface2); border: 1px solid var(--line); border-radius: 5px;
  padding: 0 5px; font-weight: 500; font-size: .92em; white-space: nowrap;
}
.prose a.ref:hover { text-decoration: none; border-color: var(--line2); }
.prose code {
  font: .86em/1 ui-monospace, "SF Mono", Menlo, monospace; color: var(--code);
  background: var(--code-bg); padding: .18em .38em; border-radius: 4px;
}
.prose pre {
  background: var(--surface); border: 1px solid var(--line); border-radius: 8px;
  padding: 12px 14px; overflow-x: auto; margin: 0 0 1em; font-size: 12.5px; line-height: 1.55;
}
.prose pre code { background: none; padding: 0; color: var(--fg); font-size: 1em; line-height: inherit; }
.prose blockquote { margin: 0 0 1em; padding: 0 0 0 14px; border-left: 2px solid var(--line2); color: var(--fg2); }
.prose hr { border: 0; border-top: 1px solid var(--line); margin: 1.6em 0; }
.prose img { max-width: 100%; border-radius: 8px; border: 1px solid var(--line); display: block; margin: .4em 0 1em; }
.prose table { border-collapse: collapse; margin: 0 0 1em; font-size: 13.5px; display: block; overflow-x: auto; }
.prose th, .prose td { border: 1px solid var(--line); padding: 6px 10px; text-align: left; }
.prose th { background: var(--surface); font-weight: 560; }
.prose details { margin: 0 0 1em; border-radius: 8px; }
.prose summary {
  cursor: default; font-weight: 560; list-style: none; display: flex; align-items: center; gap: 8px;
  margin: 0 0 .5em; color: var(--fg);
}
.prose summary::before {
  content: ""; width: 0; height: 0; border-left: 5px solid var(--fg3); border-top: 4px solid transparent;
  border-bottom: 4px solid transparent; transition: transform .15s;
}
.prose details[open] > summary::before { transform: rotate(90deg); }
.prose details > :not(summary) { padding-left: 14px; }

/* activity */
.activity { margin-top: 40px; padding-top: 26px; border-top: 1px solid var(--line); padding-bottom: 28px; }
.timeline { display: flex; flex-direction: column; gap: 14px; }
.event { display: flex; align-items: center; gap: 8px; color: var(--fg3); font-size: 12.5px; padding-left: 2px; flex-wrap: wrap; }
.event b { color: var(--fg2); font-weight: 520; }
.event .state { display: inline-block; vertical-align: -2px; margin: 0 4px 0 2px; }
.event .dot { color: var(--fg4); }
.comment {
  background: var(--surface); border: 1px solid var(--line); border-radius: 10px; padding: 12px 16px 14px;
  margin: 2px 0;
}
.comment header { display: flex; align-items: center; gap: 8px; margin-bottom: 8px; }
.comment header b { font-weight: 560; }
.comment header time { color: var(--fg3); font-size: 12.5px; }
.comment .prose { font-size: 14px; }
.reply { border-top: 1px solid var(--line); margin-top: 14px; padding-top: 12px; }
.avatar {
  border-radius: 50%; display: inline-grid; place-items: center; color: #fff; font-weight: 600;
  flex: none; position: relative; overflow: hidden; letter-spacing: 0;
}
.avatar img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; }

.message { min-height: 60vh; display: grid; place-content: center; text-align: center; gap: 8px; padding: 0 24px; }
.message-title { font-size: 15px; font-weight: 560; }
.message-detail { color: var(--fg3); max-width: 420px; line-height: 1.6; }
.message-detail code { font: 12px ui-monospace, Menlo, monospace; background: var(--code-bg); padding: 2px 5px; border-radius: 4px; color: var(--fg); }
.spinner { width: 18px; height: 18px; margin: 0 auto 6px; border: 2px solid var(--line2); border-top-color: var(--fg2); border-radius: 50%; animation: spin .7s linear infinite; }
@keyframes spin { to { transform: rotate(360deg); } }
@media (prefers-reduced-motion: reduce) { * { transition: none !important; animation: none !important; } }
`
