package main

// pageTemplate is the full HTML of the generated API page, styled like the site.
const pageTemplate = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="UTF-8">
<meta name="viewport" content="width=device-width, initial-scale=1.0">
<title>Fest — API Reference</title>
<meta name="description" content="Every declaration fest understands, generated from the Go source.">
<link rel="preconnect" href="https://fonts.googleapis.com">
<link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
<link href="https://fonts.googleapis.com/css2?family=JetBrains+Mono:ital,wght@0,400;0,500;0,700;1,400&display=swap" rel="stylesheet">
<style>
  :root{
    --bg:#08090c; --panel:#0d1017; --panel-2:#11151f; --line:#1e2531;
    --ink:#c8d3e0; --muted:#6d7b8d; --blue:#1793d1; --cyan:#38e8d0;
    --green:#4ade80; --mono:'JetBrains Mono', ui-monospace, SFMono-Regular, 'SF Mono', Menlo, Consolas, monospace;
  }
  *{margin:0;padding:0;box-sizing:border-box}
  html{scroll-behavior:smooth}
  body{font-family:var(--mono);background:var(--bg);color:var(--ink);font-size:15px;line-height:1.7;-webkit-font-smoothing:antialiased}
  a{color:var(--cyan);text-decoration:none}
  a:hover{text-decoration:underline}
  code{font-family:var(--mono);color:var(--green);font-size:.86rem}
  .bar{position:sticky;top:0;z-index:50;display:flex;align-items:center;gap:1.25rem;padding:.75rem 1.5rem;background:rgba(8,9,12,.85);backdrop-filter:blur(10px);border-bottom:1px solid var(--line);font-size:.85rem}
  .bar .prompt{color:var(--green)}
  .bar .prompt b{color:var(--cyan);font-weight:500}
  .bar nav{margin-left:auto;display:flex;gap:1.25rem;align-items:center}
  .bar nav a{color:var(--muted)}
  .bar nav a:hover{color:var(--cyan);text-decoration:none}
  .bar .gh{border:1px solid var(--line);border-radius:4px;padding:.3rem .7rem;color:var(--ink)!important}
  .bar .gh:hover{border-color:var(--blue);color:var(--cyan)!important}
  .wrap{max-width:900px;margin:0 auto;padding:0 1.5rem}
  section{padding:2.5rem 0}
  .h2{font-size:.82rem;letter-spacing:.18em;text-transform:uppercase;color:var(--muted);margin-bottom:1.5rem;display:flex;align-items:center;gap:.75rem}
  .h2::before{content:'##';color:var(--green)}
  .h2::after{content:'';flex:1;height:1px;background:var(--line)}
  .table-wrap{overflow-x:auto;border:1px solid var(--line);border-radius:8px}
  table{width:100%;border-collapse:collapse;font-size:.85rem;min-width:560px}
  th,td{padding:.6rem 1rem;text-align:left;border-bottom:1px solid var(--line);vertical-align:top}
  th{background:var(--panel-2);color:var(--muted);font-weight:500;font-size:.75rem;text-transform:uppercase;letter-spacing:.1em}
  tbody tr:hover{background:rgba(23,147,209,.06)}
  tbody tr:last-child td{border-bottom:0}
  td.sig{white-space:nowrap;color:#fff}
  td.doc{color:var(--muted);white-space:pre-wrap;tab-size:4}
  .note{margin-top:1.5rem;border:1px solid var(--line);border-left:3px solid var(--blue);border-radius:0 6px 6px 0;background:var(--panel);padding:1.2rem 1.4rem;font-size:.9rem}
  .note code{color:var(--cyan)}
  .methods{display:flex;flex-wrap:wrap;gap:.4rem;margin-top:.3rem}
  .methods code{background:var(--panel-2);border:1px solid var(--line);border-radius:3px;padding:.05rem .4rem;color:var(--cyan);font-size:.8rem}
  .iface{margin-top:.4rem}
  .iface code{background:var(--panel-2);border:1px solid var(--line);border-radius:3px;padding:.05rem .4rem;color:var(--cyan);font-size:.8rem;white-space:normal}
  footer{border-top:1px solid var(--line);padding:3rem 1.5rem;margin-top:2rem;text-align:center;color:var(--muted);font-size:.82rem}
  footer .links{margin-top:.9rem;display:flex;gap:1.25rem;justify-content:center;flex-wrap:wrap}
  footer .links a{color:var(--muted)}
  footer .links a:hover{color:var(--cyan)}
</style>
</head>
<body>

<div class="bar">
  <span class="prompt">fest@arch<b>:~$</b></span>
  <nav>
    <a href="/">home</a>
    <a class="gh" href="https://github.com/emad-elsaid/fest">★ GitHub</a>
  </nav>
</div>

<div class="wrap">
  <section>
    <div class="h2">commands</div>
    <div class="table-wrap">
      <table>
        <thead><tr><th>Command</th><th>What it does</th></tr></thead>
        <tbody>
          <tr><td class="sig"><code>diff</code></td><td class="doc">Preview what would change. Exits 1 when the system differs from the declared state.</td></tr>
          <tr><td class="sig"><code>apply</code></td><td class="doc">Sync the system to the declarations. Exits 1 when any manager fails.</td></tr>
          <tr><td class="sig"><code>save</code></td><td class="doc">Capture current state as Go code: packages, flatpak/npm/Go/gems, services, timers, groups, sysctl, ignored packages, system config and hostname.</td></tr>
          <tr><td class="sig"><code>update</code></td><td class="doc">Upgrade unlocked resources, honoring IgnorePackage pins. Exits 1 on failures.</td></tr>
          <tr><td class="sig"><code>version</code></td><td class="doc">Print the fest release this program was built against.</td></tr>
          <tr><td class="sig"><code>help</code></td><td class="doc">Show usage; --help and -h do the same.</td></tr>
          <tr><td class="sig"><code>-yes, -y, --yes</code></td><td class="doc">Flag, valid anywhere on the command line: auto-confirm every prompt for CI and scripts.</td></tr>
        </tbody>
      </table>
    </div>
    <div class="note">Declare resources in <code>init()</code> functions, then call <code>fest.Main()</code> from <code>main()</code>.</div>
  </section>

{{range .Sections}}
  <section>
    <div class="h2">{{.Title}}</div>
    <div class="table-wrap">
      <table>
        <thead><tr><th>Declaration</th><th>What it declares</th></tr></thead>
        <tbody>
{{range .Entries}}          <tr><td class="sig"><code>fest.{{.Signature}}</code></td><td class="doc">{{.Doc}}</td></tr>
{{end}}        </tbody>
      </table>
    </div>
  </section>
{{end}}

  <section>
    <div class="h2">types &amp; constants</div>
    <div class="table-wrap">
      <table>
        <thead><tr><th>Type</th><th>Purpose</th></tr></thead>
        <tbody>
{{range .Types}}          <tr><td class="sig"><code>{{.Name}}</code></td><td class="doc">{{.Doc}}{{if .Interface}}<div class="iface"><code>{{.Interface}}</code></div>{{end}}{{if .Methods}}<div class="methods">methods: {{range .Methods}}<code>{{.}}</code>{{end}}</div>{{end}}{{if .Consts}}{{range .Consts}}<div class="methods">{{.Doc}} {{range $i, $n := .Names}}{{if $i}} {{end}}<code>{{$n}}</code>{{end}}</div>{{end}}{{end}}</td></tr>
{{end}}        </tbody>
      </table>
    </div>

{{range .Consts}}
    <div class="note">{{.Doc}} <code>{{range $i, $n := .Names}}{{if $i}} {{end}}{{$n}}{{end}}</code></div>
{{end}}
    <div class="note">Plug in your own manager with <code>fest.Register(myManager{})</code>; it runs after the built-ins. The full godoc lives at <a href="https://pkg.go.dev/github.com/emad-elsaid/fest">pkg.go.dev</a>.</div>
  </section>
</div>

<footer>
  <p>Generated from the source by <code>cmd/gendocs</code> — never edit this page by hand.<br>Regenerate with <code>go run ./cmd/gendocs</code>; CI fails if it drifts.</p>
  <div class="links">
    <a href="/">Home</a>
    <a href="https://github.com/emad-elsaid/fest">GitHub</a>
    <a href="https://pkg.go.dev/github.com/emad-elsaid/fest">pkg.go.dev</a>
  </div>
</footer>

</body>
</html>
`
