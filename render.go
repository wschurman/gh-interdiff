package main

import (
	"fmt"
	"html"
	"strconv"
	"strings"
)

// EVERY interpolation below goes through esc(). Diff content and comment
// bodies are attacker-controlled: a PR can contain "<script>" in a source
// line, and this page can POST comments as the authenticated user.
func esc(s string) string {
	return html.EscapeString(s)
}

func prURL(host, repo string, pr int) string {
	return fmt.Sprintf("https://%s/%s/pull/%d", host, repo, pr)
}

func commitURL(host, repo, sha string) string {
	return fmt.Sprintf("https://%s/%s/commit/%s", host, repo, sha)
}

// commitLink renders sha as a link to its commit page, shortened to n chars.
func commitLink(host, repo, sha string, n int) string {
	if sha == "" {
		return ""
	}
	return fmt.Sprintf("<a href=\"%s\" target=_blank rel=noopener>%s</a>",
		esc(commitURL(host, repo, sha)), esc(short(sha, n)))
}

const cssText = `
:root{--bg:#fff;--fg:#1f2328;--mut:#59636e;--bd:#d1d9e0;--sub:#f6f8fa;
--add:#e6ffec;--addb:#aceebb;--del:#ffebe9;--delb:#ffcecb;--acc:#0969da;
--sc:#6e7781;--sk:#cf222e;--ss:#0a3069;--sn:#0550ae;--sf:#8250df;--stag:#116329}
@media(prefers-color-scheme:dark){:root{--bg:#0d1117;--fg:#e6edf3;--mut:#9198a1;
--bd:#3d444d;--sub:#151b23;--add:#12261e;--addb:#2ea04326;--del:#25171c;
--delb:#f8514926;--acc:#4493f8;
--sc:#8b949e;--sk:#ff7b72;--ss:#a5d6ff;--sn:#79c0ff;--sf:#d2a8ff;--stag:#7ee787}}
.hl-c{color:var(--sc)}.hl-k{color:var(--sk)}.hl-s{color:var(--ss)}
.hl-n{color:var(--sn)}.hl-fn{color:var(--sf)}.hl-tag{color:var(--stag)}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--fg);
font:14px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif}
header{position:sticky;top:0;z-index:5;background:var(--bg);
border-bottom:1px solid var(--bd);padding:12px 20px}
h1{font-size:16px;font-weight:600;margin:0 0 6px}
.meta{color:var(--mut);font-size:12px;font-family:ui-monospace,monospace}
header h1 a{color:inherit;text-decoration:none}
header h1 a:hover{text-decoration:underline}
.meta a,.cm a{color:var(--acc);text-decoration:none}
.meta a:hover,.cm a:hover{text-decoration:underline}
.warn{background:var(--del);border:1px solid var(--delb);border-radius:6px;
padding:8px 12px;margin:10px 0;font-size:13px}
.wrap{display:flex;align-items:flex-start;gap:20px;padding:20px}
nav{position:sticky;top:88px;flex:0 0 240px;font-size:12px;
max-height:80vh;overflow:auto}
nav a{display:block;color:var(--fg);text-decoration:none;padding:3px 6px;
border-radius:4px;font-family:ui-monospace,monospace;overflow:hidden;
text-overflow:ellipsis;white-space:nowrap}
nav a:hover{background:var(--sub)}
main{flex:1;min-width:0}
.file{border:1px solid var(--bd);border-radius:6px;margin-bottom:16px;
overflow:hidden}
.fh{background:var(--sub);padding:8px 12px;font-family:ui-monospace,monospace;
font-size:12px;cursor:pointer;display:flex;gap:8px;align-items:center;
border-bottom:1px solid var(--bd)}
.fh .st{color:var(--mut);font-size:11px}
table{width:100%;border-collapse:collapse;
font:12px/20px ui-monospace,SFMono-Regular,Menlo,monospace}
td{padding:0 8px;vertical-align:top}
td.n{width:1%;min-width:44px;text-align:right;color:var(--mut);
user-select:none;border-right:1px solid var(--bd)}
td.c{white-space:pre-wrap;word-break:break-word;width:100%}
tr.add td.c{background:var(--add)} tr.add td.n{background:var(--addb)}
tr.del td.c{background:var(--del)} tr.del td.n{background:var(--delb)}
tr.hh td{background:var(--sub);color:var(--mut);padding:2px 8px}
tr.can td.c{cursor:pointer}
tr.can:hover td.n:last-of-type::after{content:"+";color:var(--acc);
font-weight:700;margin-left:4px}
.cm{background:var(--sub);border-top:1px solid var(--bd);
border-bottom:1px solid var(--bd);padding:10px 14px;font-family:inherit}
.cm .who{font-weight:600;font-size:12px}
.cm .st{font-weight:400;color:var(--mut);font-size:11px}
.cm.out{background:var(--bg);border-left:3px solid var(--delb)}
.pill{display:inline-block;font-size:10px;font-weight:600;padding:1px 6px;
border-radius:20px;background:var(--delb);color:var(--fg);
text-transform:uppercase;letter-spacing:.4px;vertical-align:1px}
.cm .body{white-space:pre-wrap;font-size:13px;margin-top:4px}
.box{padding:10px 14px;background:var(--sub);border-top:1px solid var(--bd)}
textarea{width:100%;min-height:70px;font:13px/1.5 inherit;padding:8px;
border:1px solid var(--bd);border-radius:6px;background:var(--bg);
color:var(--fg);resize:vertical}
button{font:13px inherit;padding:5px 12px;border-radius:6px;cursor:pointer;
border:1px solid var(--bd);background:var(--bg);color:var(--fg)}
button.p{background:var(--acc);color:#fff;border-color:transparent}
.margin{border:1px solid var(--bd);border-radius:6px;padding:12px 16px;
margin-bottom:16px;background:var(--sub)}
.empty{padding:40px;text-align:center;color:var(--mut)}
`

const jsText = `
function tog(id){var t=document.getElementById(id);
t.style.display=t.style.display==='none'?'':'none'}
function openBox(tr,path,line){
  if(tr.nextElementSibling&&tr.nextElementSibling.className==='boxrow')return;
  var r=document.createElement('tr');r.className='boxrow';
  var td=document.createElement('td');td.colSpan=3;td.className='box';
  var ta=document.createElement('textarea');
  ta.placeholder='Comment on '+path+' line '+line;
  var bar=document.createElement('div');bar.style.marginTop='8px';
  var ok=document.createElement('button');ok.className='p';ok.textContent='Comment';
  var no=document.createElement('button');no.textContent='Cancel';
  no.style.marginLeft='8px';
  bar.appendChild(ok);bar.appendChild(no);
  td.appendChild(ta);td.appendChild(bar);r.appendChild(td);
  tr.parentNode.insertBefore(r,tr.nextSibling);ta.focus();
  no.onclick=function(){r.remove()};
  ok.onclick=function(){
    if(!ta.value.trim())return;
    ok.disabled=true;ok.textContent='Posting...';
    fetch('/comment?t='+encodeURIComponent(PRS_TOKEN),{method:'POST',
      headers:{'Content-Type':'application/json','X-PR-Since-Token':PRS_TOKEN},
      body:JSON.stringify({path:path,line:line,body:ta.value})})
    .then(function(x){return x.json()})
    .then(function(j){
      if(j.error){ok.disabled=false;ok.textContent='Comment';alert(j.error);return}
      var c=document.createElement('tr');var ct=document.createElement('td');
      ct.colSpan=3;ct.className='cm';
      ct.innerHTML='<div class="who"></div><div class="body"></div>';
      ct.querySelector('.who').textContent=j.login+' (just now)';
      ct.querySelector('.body').textContent=ta.value;
      c.appendChild(ct);r.parentNode.insertBefore(c,r);r.remove();
    }).catch(function(err){ok.disabled=false;ok.textContent='Comment';
      alert(String(err))});
  };
}
document.addEventListener('click',function(ev){
  var tr=ev.target.closest?ev.target.closest('tr.can'):null;
  if(!tr||ev.target.tagName==='TEXTAREA'||ev.target.tagName==='BUTTON')return;
  openBox(tr,tr.dataset.path,tr.dataset.line);
});
`

// commentRow renders one comment as a table row. Outdated ones are visually
// distinct.
func commentRow(c *comment, host, repo string) string {
	cls, tag := "cm", ""
	if c.badge != nil {
		link := commitLink(host, repo, c.badge.commitID, 7)
		if c.badge.kind == "outdated" {
			cls = "cm out"
			tag = fmt.Sprintf(" <span class=pill>outdated</span>"+
				" <span class=st>&middot; was %s:%d @ %s</span>",
				esc(c.badge.origPath), c.badge.origLine, link)
		} else {
			tag = fmt.Sprintf(" <span class=st>&middot; relocated from "+
				"%s:%d @ %s</span>",
				esc(c.badge.origPath), c.badge.origLine, link)
		}
	}
	return fmt.Sprintf("<tr><td colspan=3 class='%s'>"+
		"<div class=who>%s%s</div>"+
		"<div class=body>%s</div></td></tr>",
		cls, esc(c.User.Login), tag, esc(c.Body))
}

func renderPage(ctx *viewContext, token string) string {
	byNew := map[rowKey][]*comment{}
	byOld := map[rowKey][]*comment{}
	for _, c := range ctx.Live {
		key := rowKey{c.placePath, c.placeLine}
		if c.placeSide == "old" {
			byOld[key] = append(byOld[key], c)
		} else {
			byNew[key] = append(byNew[key], c)
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "<!doctype html><meta charset=utf-8>"+
		"<title>%s#%d since review</title>"+
		"<style>%s</style><header>", esc(ctx.Repo), ctx.PR, cssText)
	pr := prURL(ctx.Host, ctx.Repo, ctx.PR)
	fmt.Fprintf(&b, "<h1><a href=\"%s\" target=_blank rel=noopener>%s</a></h1>",
		esc(pr), esc(ctx.Title))
	fmt.Fprintf(&b, "<div class=meta>"+
		"<a href=\"%s\" target=_blank rel=noopener>%s#%d</a> &nbsp;|&nbsp; "+
		"reviewed %s &rarr; now %s &nbsp;|&nbsp; base %s &rarr; %s</div>",
		esc(pr), esc(ctx.Repo), ctx.PR,
		commitLink(ctx.Host, ctx.Repo, ctx.HeadT, 12),
		commitLink(ctx.Host, ctx.Repo, ctx.HeadNow, 12),
		commitLink(ctx.Host, ctx.Repo, ctx.BaseT, 12),
		commitLink(ctx.Host, ctx.Repo, ctx.BaseNow, 12))
	if len(ctx.Conflicts) > 0 {
		var codes []string
		for _, c := range ctx.Conflicts {
			codes = append(codes, "<code>"+esc(c)+"</code>")
		}
		b.WriteString("<div class=warn><b>Normalization conflicted</b> on " +
			strings.Join(codes, ", ") +
			". Those files are shown against the full PR diff.</div>")
	}
	b.WriteString("</header><div class=wrap><nav>")
	for i, f := range ctx.Files {
		fmt.Fprintf(&b, "<a href='#f%d'>%s</a>", i, esc(f.Path))
	}
	b.WriteString("</nav><main>")

	if len(ctx.Files) == 0 {
		fmt.Fprintf(&b, "<div class=empty><b>No substantive changes since your "+
			"review.</b><br>Rebase onto %s new commit(s) only.</div>",
			esc(ctx.NewCommits))
	}

	for i, f := range ctx.Files {
		adds, dels := 0, 0
		for _, h := range f.Hunks {
			for _, l := range h.Lines {
				switch l.Kind {
				case "add":
					adds++
				case "del":
					dels++
				}
			}
		}
		label := esc(f.Path)
		if f.Status == "renamed" && f.OldPath != "" {
			label = esc(f.OldPath) + " &rarr; " + esc(f.Path)
		}
		fmt.Fprintf(&b, "<div class=file id='f%d'>"+
			"<div class=fh onclick=\"tog('b%d')\">"+
			"<b>%s</b><span class=st>%s +%d -%d</span></div><div id='b%d'>",
			i, i, label, f.Status, adds, dels, i)
		if f.Binary {
			b.WriteString("<div class=box>Binary file not shown.</div>")
		}
		left := f.OldPath
		if left == "" {
			left = f.Path
		}
		lexer := lexerFor(f.Path)
		for _, h := range f.Hunks {
			// Highlight each side of the hunk as one unit so multi-line
			// constructs (block comments, strings) color correctly. Context
			// lines belong to both sides; added lines only to the new side,
			// deleted lines only to the old side.
			var newSrc, oldSrc []string
			for _, l := range h.Lines {
				if l.Kind != "del" {
					newSrc = append(newSrc, l.Text)
				}
				if l.Kind != "add" {
					oldSrc = append(oldSrc, l.Text)
				}
			}
			newHL := highlightLines(strings.Join(newSrc, "\n"), lexer, len(newSrc))
			oldHL := highlightLines(strings.Join(oldSrc, "\n"), lexer, len(oldSrc))
			ni, oi := 0, 0

			fmt.Fprintf(&b, "<table><tr class=hh><td class=n></td><td class=n></td>"+
				"<td class=c>%s</td></tr>", esc(h.Header))
			for _, l := range h.Lines {
				cls := map[string]string{"add": "add", "del": "del", "ctx": ""}[l.Kind]
				clickable := ""
				if l.New != 0 {
					cls = strings.TrimSpace(cls + " can")
					clickable = fmt.Sprintf(" data-path=\"%s\" data-line=\"%d\"",
						esc(f.Path), l.New)
				}
				oldNo, newNo := "", ""
				if l.Old != 0 {
					oldNo = strconv.Itoa(l.Old)
				}
				if l.New != 0 {
					newNo = strconv.Itoa(l.New)
				}
				var code string
				switch l.Kind {
				case "del":
					code = oldHL[oi]
					oi++
				case "add":
					code = newHL[ni]
					ni++
				default:
					code = newHL[ni]
					ni++
					oi++
				}
				fmt.Fprintf(&b, "<tr class='%s'%s>"+
					"<td class=n>%s</td><td class=n>%s</td>"+
					"<td class=c>%s</td></tr>",
					cls, clickable, oldNo, newNo, code)
				here := append([]*comment{}, byNew[rowKey{f.Path, l.New}]...)
				if l.Kind == "del" {
					here = append(here, byOld[rowKey{left, l.Old}]...)
				}
				for _, c := range here {
					b.WriteString(commentRow(c, ctx.Host, ctx.Repo))
				}
			}
			b.WriteString("</table>")
		}
		b.WriteString("</div></div>")
	}

	if len(ctx.Margin) > 0 {
		fmt.Fprintf(&b, "<div class=margin><b>%d comment(s) "+
			"not placeable in this view</b> "+
			"<span class=meta>(outdated, left-side, or anchored to an "+
			"older commit)</span>", len(ctx.Margin))
		for _, c := range ctx.Margin {
			first := ""
			if lines := strings.SplitN(c.Body, "\n", 2); len(lines) > 0 {
				first = strings.TrimSuffix(lines[0], "\r")
			}
			if r := []rune(first); len(r) > 160 {
				first = string(r[:160])
			}
			fmt.Fprintf(&b, "<div style='margin-top:8px'><code>%s</code> "+
				"&mdash; <b>%s</b>: %s</div>",
				esc(c.Path), esc(c.User.Login), esc(first))
		}
		b.WriteString("</div>")
	}

	// token is a server-generated hex string, so it is a safe JS string
	// literal on its own.
	fmt.Fprintf(&b, "</main></div><script>var PRS_TOKEN=%q;\n%s</script>",
		token, jsText)
	return b.String()
}
