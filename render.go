package main

import (
	"encoding/json"
	"fmt"
	"html"
	"strconv"
	"strings"
	"time"
)

// EVERY interpolation below goes through esc(). Diff content and comment
// bodies are attacker-controlled: a PR can contain "<script>" in a source
// line, and this page can POST comments as the authenticated user.
func esc(s string) string {
	return html.EscapeString(s)
}

// faviconLink is an inline SVG favicon (a diff glyph: green add bar over red
// remove bar). "#" in the hex colors is URL-encoded as %23 because it would
// otherwise start a data-URI fragment. The CSP allows img-src data: for it.
const faviconLink = `<link rel=icon href="data:image/svg+xml,` +
	`<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 16 16'>` +
	`<rect width='16' height='16' rx='3' fill='%230d1117'/>` +
	`<rect x='3' y='4.5' width='10' height='2.5' rx='1.25' fill='%233fb950'/>` +
	`<rect x='3' y='9' width='10' height='2.5' rx='1.25' fill='%23f85149'/>` +
	`</svg>">`

// Octicons (MIT-licensed, from GitHub's icon set), inlined so the page needs
// no external resources.
const folderSVG = `<svg class=ic viewBox="0 0 16 16" width=16 height=16 aria-hidden=true><path fill="currentColor" d="M1.75 1A1.75 1.75 0 0 0 0 2.75v10.5C0 14.216.784 15 1.75 15h12.5A1.75 1.75 0 0 0 16 13.25v-8.5A1.75 1.75 0 0 0 14.25 3H7.5a.25.25 0 0 1-.2-.1l-.9-1.2C6.07 1.26 5.55 1 5 1H1.75Z"></path></svg>`

const commentSVG = `<svg class=ic viewBox="0 0 16 16" width=14 height=14 aria-hidden=true><path fill="currentColor" d="M1 2.75C1 1.784 1.784 1 2.75 1h10.5c.966 0 1.75.784 1.75 1.75v7.5A1.75 1.75 0 0 1 13.25 12H9.06l-2.573 2.573A1.458 1.458 0 0 1 4 13.543V12H2.75A1.75 1.75 0 0 1 1 10.25Z"></path></svg>`

// statusIcon renders a small square badge for a file's change kind, colored
// like GitHub's file tree.
func statusIcon(status string) string {
	cls, sym := "si-mod", "±"
	switch status {
	case "added":
		cls, sym = "si-add", "+"
	case "deleted":
		cls, sym = "si-del", "−"
	case "renamed":
		cls, sym = "si-ren", "→"
	}
	return fmt.Sprintf("<span class=\"si %s\">%s</span>", cls, sym)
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
--ok:#1a7f37;--warn:#9a6700;--bad:#cf222e;--pillrev-bg:#ddf4ff;--pillrev-fg:#0969da;
--overlay:#ffffffb3;
--sc:#6e7781;--sk:#cf222e;--ss:#0a3069;--sn:#0550ae;--sf:#8250df;--stag:#116329;
--chev:url("data:image/svg+xml,<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 16 16'><path d='M12.78 5.22a.75.75 0 0 1 0 1.06l-4.25 4.25a.75.75 0 0 1-1.06 0L3.22 6.28a.75.75 0 1 1 1.06-1.06L8 8.94l3.72-3.72a.75.75 0 0 1 1.06 0Z'/></svg>")}
@media(prefers-color-scheme:dark){:root{--bg:#0d1117;--fg:#e6edf3;--mut:#9198a1;
--bd:#3d444d;--sub:#151b23;--add:#12261e;--addb:#2ea04326;--del:#25171c;
--delb:#f8514926;--acc:#4493f8;--ok:#3fb950;--warn:#d29922;--bad:#f85149;
--pillrev-bg:#388bfd26;--pillrev-fg:#4493f8;--overlay:#0d1117b3;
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
.vpick{position:relative;display:inline-block;margin-top:8px}
.vbtn{display:inline-flex;align-items:center;gap:6px;cursor:pointer;
list-style:none;padding:4px 10px;border:1px solid var(--bd);border-radius:6px;
background:var(--bg);font-size:12px;font-family:ui-monospace,monospace}
.vbtn::-webkit-details-marker{display:none}
.vmenu{position:absolute;z-index:10;top:100%;left:0;margin-top:4px;
min-width:480px;max-width:90vw;max-height:60vh;overflow:auto;background:var(--bg);
border:1px solid var(--bd);border-radius:8px;box-shadow:0 8px 24px #0006;padding:4px}
.vhead,.vrow{display:grid;grid-template-columns:28px 28px 1fr;align-items:center;
gap:8px;padding:5px 8px}
.vhead{font-size:10px;text-transform:uppercase;letter-spacing:.4px;
color:var(--mut);position:sticky;top:0;background:var(--bg);text-align:center}
.vhead span:last-child{text-align:left}
.vrow{border-radius:6px;cursor:pointer}
.vrow:hover{background:var(--sub)}
.vrow.unavail{opacity:.5;cursor:default}
.vrow input{margin:0 auto}
input[name=vbase]{accent-color:var(--bad)}
input[name=vtarget]{accent-color:var(--ok)}
.vlabel{display:flex;align-items:center;gap:6px;min-width:0;font-size:12px}
.vtext{overflow:hidden;text-overflow:ellipsis;white-space:nowrap;min-width:0}
.vlabel .sha{font-family:ui-monospace,monospace}
.vmark{flex:0 0 auto;font-size:10px;font-weight:600;padding:1px 8px;
border-radius:20px;background:var(--sub);border:1px solid var(--bd);
color:var(--fg);white-space:nowrap}
.vmark.review{background:var(--pillrev-bg);border-color:transparent;
color:var(--pillrev-fg)}
.meta a,.cm a{color:var(--acc);text-decoration:none}
.meta a:hover,.cm a:hover{text-decoration:underline}
.warn{background:var(--del);border:1px solid var(--delb);border-radius:6px;
padding:8px 12px;margin:10px 0;font-size:13px}
.wrap{display:flex;align-items:flex-start;gap:12px;padding:20px}
nav{position:sticky;top:88px;flex:0 0 auto;width:260px;min-width:160px;
max-width:70vw;font-size:13px;max-height:calc(100vh - 108px);overflow:auto}
.divider{flex:0 0 5px;align-self:stretch;cursor:col-resize;border-radius:3px;
background:transparent}
.divider:hover,.divider.drag{background:var(--acc)}
.filter{width:100%;padding:5px 10px;margin-bottom:8px;border:1px solid var(--bd);
border-radius:6px;background:var(--bg);color:var(--fg);font:13px inherit}
.tree{line-height:1.9}
.td>summary{display:flex;align-items:center;gap:6px;cursor:pointer;
padding:1px 6px 1px 0;border-radius:4px;list-style:none;white-space:nowrap}
.td>summary::-webkit-details-marker{display:none}
.td>summary::before{content:"";flex:0 0 auto;width:12px;height:12px;
margin-right:-2px;background:currentColor;color:var(--mut);
-webkit-mask:var(--chev) center/12px no-repeat;mask:var(--chev) center/12px no-repeat;
transform:rotate(-90deg);transition:transform .12s}
.td[open]>summary::before{transform:rotate(0)}
.td>summary:hover,.tf:hover{background:var(--sub)}
.tf{display:flex;align-items:center;gap:6px;color:var(--fg);
text-decoration:none;padding:1px 6px 1px 18px;border-radius:4px;white-space:nowrap}
.tn{overflow:hidden;text-overflow:ellipsis}
.ic{flex:0 0 auto}
.td .ic{color:var(--acc)}
.si{flex:0 0 auto;display:inline-flex;width:16px;height:16px;
align-items:center;justify-content:center;border:1px solid;border-radius:3px;
font-size:11px;font-weight:700;line-height:1}
.si-add{color:var(--ok);border-color:var(--ok)}
.si-mod{color:var(--warn);border-color:var(--warn)}
.si-del{color:var(--bad);border-color:var(--bad)}
.si-ren{color:var(--acc);border-color:var(--acc)}
.cbadge{margin-left:auto;padding-left:6px;display:inline-flex;align-items:center;
gap:2px;color:var(--mut);font-size:11px}
main{flex:1;min-width:0}
.file{border:1px solid var(--bd);border-radius:6px;margin-bottom:16px;
overflow:hidden;scroll-margin-top:96px}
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
.pill{display:inline-block;font-size:10px;font-weight:600;padding:1px 6px;
border-radius:20px;background:var(--delb);color:var(--fg);
text-transform:uppercase;letter-spacing:.4px;vertical-align:1px}
.box{padding:10px 14px;background:var(--sub);border-top:1px solid var(--bd)}
textarea{width:100%;min-height:70px;font:13px/1.5 inherit;padding:8px;
border:1px solid var(--bd);border-radius:6px;background:var(--bg);
color:var(--fg);resize:vertical}
button{font:13px inherit;padding:5px 12px;border-radius:6px;cursor:pointer;
border:1px solid var(--bd);background:var(--bg);color:var(--fg)}
button.p{background:var(--acc);color:#fff;border-color:transparent}
.margin{border:1px solid var(--bd);border-radius:6px;padding:12px 16px;
margin-bottom:16px;background:var(--sub)}
.margin .thread{margin-top:8px}
.fthreads{padding:12px;background:var(--sub);border-bottom:1px solid var(--bd);
display:flex;flex-direction:column;gap:10px}
/* A conversation card: the inline .cthread and the standalone .thread share
   the same header + body + comment styling. */
.cmwrap{padding:8px 14px;background:var(--sub);border-top:1px solid var(--bd);
border-bottom:1px solid var(--bd)}
.cthread,.thread{border:1px solid var(--bd);border-radius:6px;
background:var(--bg);overflow:hidden;font:13px/1.5 -apple-system,
BlinkMacSystemFont,"Segoe UI",sans-serif}
.cthread[open]{}
.cthread.out,.thread.out{border-color:var(--delb)}
.chead,.thead{display:flex;align-items:center;gap:6px;flex-wrap:wrap;
padding:8px 12px;background:var(--sub);border-bottom:1px solid var(--bd);
font-size:12px;color:var(--mut)}
.chead{cursor:pointer;list-style:none}
.chead::-webkit-details-marker{display:none}
.chead::before{content:"";width:12px;height:12px;flex:0 0 auto;
background:currentColor;-webkit-mask:var(--chev) center/12px no-repeat;
mask:var(--chev) center/12px no-repeat;transform:rotate(-90deg);
transition:transform .12s}
.cthread[open] .chead::before{transform:rotate(0)}
.tlabel{font-weight:600;color:var(--fg)}
.cbody{background:var(--bg)}
.comment{display:flex;gap:8px;padding:10px 12px}
.comment+.comment{border-top:1px solid var(--bd)}
.avatar{width:20px;height:20px;border-radius:50%;flex:0 0 auto;
display:inline-flex;align-items:center;justify-content:center;
background:hsl(var(--h) 55% 45%);color:#fff;font-size:11px;font-weight:600}
.cmain{flex:1;min-width:0}
.cwho{font-weight:600;font-size:13px}
.cwho .st{font-weight:400;color:var(--mut);font-size:12px;margin-left:4px}
.ctext{white-space:pre-wrap;word-break:break-word;font-size:13px;margin-top:2px}
.empty{padding:40px;text-align:center;color:var(--mut)}
.spinner{display:none;position:fixed;left:0;right:0;bottom:0;top:0;z-index:20;
align-items:flex-start;justify-content:center;background:var(--overlay)}
.spin{margin-top:15vh;width:34px;height:34px;border:3px solid var(--bd);
border-top-color:var(--acc);border-radius:50%;animation:spin .8s linear infinite}
@keyframes spin{to{transform:rotate(360deg)}}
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
    fetch('/comment?t='+encodeURIComponent(IDIFF_TOKEN),{method:'POST',
      headers:{'Content-Type':'application/json','X-Interdiff-Token':IDIFF_TOKEN},
      body:JSON.stringify({path:path,line:line,body:ta.value,
        base:IDIFF_BASE,target:IDIFF_TARGET})})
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
  var vp=document.querySelector('details.vpick');
  if(vp&&vp.open&&!vp.contains(ev.target))vp.removeAttribute('open');
  var tr=ev.target.closest?ev.target.closest('tr.can'):null;
  if(!tr||ev.target.tagName==='TEXTAREA'||ev.target.tagName==='BUTTON')return;
  openBox(tr,tr.dataset.path,tr.dataset.line);
});
function filterTree(q){
  q=q.trim().toLowerCase();
  document.querySelectorAll('a.tf').forEach(function(a){
    a.style.display=(!q||a.dataset.path.indexOf(q)>=0)?'':'none';
  });
  document.querySelectorAll('details.td').forEach(function(d){
    var vis=false;
    d.querySelectorAll('a.tf').forEach(function(a){if(a.style.display!=='none')vis=true;});
    d.style.display=vis?'':'none';
    if(q?vis:true)d.open=true;
  });
}
var flt=document.getElementById('filter');
if(flt)flt.addEventListener('input',function(){filterTree(this.value);});
function goVersion(){
  var b=document.querySelector('input[name=vbase]:checked');
  var t=document.querySelector('input[name=vtarget]:checked');
  if(!b||!t)return;
  var sp=document.getElementById('spinner');
  if(sp){var h=document.querySelector('header');
    sp.style.top=(h?h.offsetHeight:0)+'px';sp.style.display='flex';}
  location.assign('/?base='+encodeURIComponent(b.value)+
    '&target='+encodeURIComponent(t.value)+'&t='+encodeURIComponent(IDIFF_TOKEN));
}
document.querySelectorAll('input[name=vbase],input[name=vtarget]').forEach(
  function(el){el.addEventListener('change',goVersion);});
// Hold a request open so the server knows this tab is alive; when the tab
// closes it drops and the server exits.
if(window.fetch)fetch('/alive'+location.search,{cache:'no-store'}).catch(function(){});
(function(){
  var nav=document.querySelector('nav'),dv=document.getElementById('divider');
  if(!nav||!dv)return;
  try{var w=localStorage.getItem('prs-navw');if(w)nav.style.width=w+'px';}catch(e){}
  var sx,sw,drag=false;
  dv.addEventListener('mousedown',function(e){
    drag=true;sx=e.clientX;sw=nav.offsetWidth;dv.classList.add('drag');
    document.body.style.userSelect='none';e.preventDefault();
  });
  window.addEventListener('mousemove',function(e){
    if(!drag)return;
    var w=sw+(e.clientX-sx);
    w=Math.max(160,Math.min(w,Math.round(window.innerWidth*0.7)));
    nav.style.width=w+'px';
  });
  window.addEventListener('mouseup',function(){
    if(!drag)return;drag=false;dv.classList.remove('drag');
    document.body.style.userSelect='';
    try{localStorage.setItem('prs-navw',String(nav.offsetWidth));}catch(e){}
  });
})();
`

// threadTag returns the badge/provenance suffix for a thread's root, and
// whether the thread is outdated.
func threadTag(root *comment, host, repo string) (outdated bool, tag string) {
	if root.badge == nil {
		return false, ""
	}
	link := commitLink(host, repo, root.badge.commitID, 7)
	if root.badge.kind == "outdated" {
		return true, fmt.Sprintf(" <span class=pill>outdated</span>"+
			" <span class=st>&middot; was %s:%d @ %s</span>",
			esc(root.badge.origPath), root.badge.origLine, link)
	}
	return false, fmt.Sprintf(" <span class=st>&middot; relocated from "+
		"%s:%d @ %s</span>", esc(root.badge.origPath), root.badge.origLine, link)
}

// avatar renders a small monogram stand-in for a user's avatar (external
// images are blocked by the CSP). The hue is derived from the login so a given
// user is always the same color.
func avatar(login string) string {
	ch := "?"
	if login != "" {
		ch = strings.ToUpper(string([]rune(login)[:1]))
	}
	h := 0
	for _, r := range login {
		h = (h*31 + int(r)) % 360
	}
	return fmt.Sprintf("<span class=avatar style=\"--h:%d\">%s</span>", h, esc(ch))
}

// commentCard renders one comment: avatar, author, relative time, body.
func commentCard(c *comment) string {
	when := ""
	if w := humanizeTime(c.CreatedAt); w != "" {
		when = fmt.Sprintf(" <span class=st>%s</span>", esc(w))
	}
	return fmt.Sprintf("<div class=comment>%s<div class=cmain>"+
		"<div class=cwho>%s%s</div><div class=ctext>%s</div></div></div>",
		avatar(c.User.Login), esc(c.User.Login), when, esc(c.Body))
}

func commentBlocks(t *thread) string {
	var s strings.Builder
	for _, c := range t.comments {
		s.WriteString(commentCard(c))
	}
	return s.String()
}

// lineRef is the GitHub-style anchor label for a thread's root, e.g. "R4365"
// for a right-side line or "L120" for a left-side one.
func lineRef(c *comment) string {
	side := "R"
	if c.placeSide == "old" {
		side = "L"
	}
	line := c.placeLine
	if line == 0 && c.Line != nil {
		line = *c.Line
	}
	return fmt.Sprintf("%s%d", side, line)
}

// threadRow renders an inline thread as one diff table row: a collapsible,
// bordered card styled like GitHub's inline conversation.
func threadRow(t *thread, host, repo string) string {
	outdated, tag := threadTag(t.root, host, repo)
	cls := "cthread"
	if outdated {
		cls += " out"
	}
	return fmt.Sprintf("<tr><td colspan=3 class=cmwrap>"+
		"<details class='%s' open><summary class=chead>"+
		"<span class=tlabel>Comment on line %s</span>%s</summary>"+
		"<div class=cbody>%s</div></details></td></tr>",
		cls, esc(lineRef(t.root)), tag, commentBlocks(t))
}

// threadBox renders a thread as a standalone card, used above a file's code
// (Graphite-style) and in the margin. showPath prefixes the file name, which
// the margin needs since the box is not under a file heading.
func threadBox(t *thread, host, repo string, showPath bool) string {
	root := t.root
	outdated, tag := threadTag(root, host, repo)
	loc := "the file"
	if root.Line != nil {
		loc = fmt.Sprintf("line %d", *root.Line)
	}
	path := ""
	if showPath {
		path = fmt.Sprintf("<code>%s</code> &middot; ", esc(root.Path))
	}
	cls := "thread"
	if outdated {
		cls = "thread out"
	}
	return fmt.Sprintf("<div class='%s'><div class=thead>%s"+
		"<span class=tlabel>Thread on %s</span>%s</div>"+
		"<div class=cbody>%s</div></div>",
		cls, path, esc(loc), tag, commentBlocks(t))
}

// humanizeTime turns an RFC3339 timestamp into a short relative label. It
// returns "" when the input is empty or unparseable.
func humanizeTime(iso string) string {
	if iso == "" {
		return ""
	}
	ts, err := time.Parse(time.RFC3339, iso)
	if err != nil {
		return ""
	}
	d := time.Since(ts)
	switch {
	case d < 0:
		return "just now"
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	default:
		return ts.Format("Jan 2, 2006")
	}
}

// renderPicker draws the base/target version selector, mirroring Graphite's
// two-column chooser. The current base is ctx.HeadT, the current target is
// ctx.HeadNow. Selecting reloads the page with ?base=&target=.
// versionName maps a head SHA to its "vN" label, falling back to a short SHA.
func versionName(ctx *viewContext, sha string) string {
	for i, v := range ctx.Versions {
		if v.SHA == sha {
			return fmt.Sprintf("v%d", i+1)
		}
	}
	return short(sha, 7)
}

func renderPicker(ctx *viewContext) string {
	if len(ctx.Versions) == 0 {
		return ""
	}
	baseName := "Base"
	if !ctx.FullBase {
		baseName = versionName(ctx, ctx.HeadT)
	}
	targetName := versionName(ctx, ctx.HeadNow)

	var b strings.Builder
	fmt.Fprintf(&b, "<details class=vpick><summary class=vbtn>"+
		"%s &rarr; %s <span class=st>&#9662;</span></summary>"+
		"<div class=vmenu><div class=vhead><span>B</span><span>T</span>"+
		"<span>version</span></div>", esc(baseName), esc(targetName))

	// A "Base" row at the top diffs the whole PR. It can only be a base.
	baseChk := ""
	if ctx.FullBase {
		baseChk = " checked"
	}
	fmt.Fprintf(&b, "<label class=vrow>"+
		"<input type=radio name=vbase value=\"%s\"%s><span></span>"+
		"<span class=vlabel>Base <span class=st>full PR</span></span></label>",
		fullBaseRef, baseChk)

	for i, v := range ctx.Versions {
		rowCls := "vrow"
		dis := ""
		if !v.Available {
			rowCls += " unavail"
			dis = " disabled"
		}
		baseChk, targetChk := "", ""
		if !ctx.FullBase && v.SHA == ctx.HeadT {
			baseChk = " checked"
		}
		if v.SHA == ctx.HeadNow {
			targetChk = " checked"
		}
		mark := ""
		if v.Label != "" {
			mcls := "vmark"
			if v.Label == labelLastReview {
				mcls = "vmark review"
			}
			mark = fmt.Sprintf(" <span class='%s'>%s</span>", mcls, esc(v.Label))
		}
		when := formatWhen(v.When)
		fmt.Fprintf(&b, "<label class='%s'>"+
			"<input type=radio name=vbase value=\"%s\"%s%s>"+
			"<input type=radio name=vtarget value=\"%s\"%s%s>"+
			"<span class=vlabel><span class=vtext>v%d <span class=sha>%s</span> "+
			"<span class=st>%s</span></span>%s</span></label>",
			rowCls, esc(v.SHA), baseChk, dis, esc(v.SHA), targetChk, dis,
			i+1, esc(short(v.SHA, 7)), esc(when), mark)
	}
	b.WriteString("</div></details>")
	return b.String()
}

// pageTitle is the browser-tab title: the PR title (when known) followed by
// the repo#pr reference.
func pageTitle(repo string, pr int, title string) string {
	if title != "" {
		return fmt.Sprintf("%s · %s#%d", title, repo, pr)
	}
	return fmt.Sprintf("%s#%d", repo, pr)
}

// pageHead writes the doctype, favicon, title, style, and the opening <header>
// tag — the shell shared by the real, loading, and error pages. It does not
// emit the <h1>, since the real page's heading is a link while the others are
// plain text.
func pageHead(b *strings.Builder, repo string, pr int, title string) {
	b.WriteString("<!doctype html><meta charset=utf-8>")
	b.WriteString(faviconLink)
	fmt.Fprintf(b, "<title>%s</title><style>%s</style><header>",
		esc(pageTitle(repo, pr, title)), cssText)
}

// renderLoading is served while the background warmup computes the default
// view. It reloads itself until the real page is ready.
func renderLoading(repo string, pr int, title string) string {
	var b strings.Builder
	pageHead(&b, repo, pr, title)
	if title != "" {
		fmt.Fprintf(&b, "<h1>%s</h1>", esc(title))
	}
	fmt.Fprintf(&b, "<div class=meta>%s#%d &middot; loading the diff&hellip;</div>",
		esc(repo), pr)
	b.WriteString("</header><div class=spin style=\"margin:18vh auto\"></div>" +
		"<script>if(window.fetch)fetch('/alive'+location.search," +
		"{cache:'no-store'}).catch(function(){});" +
		"setTimeout(function(){location.reload()},700)</script>")
	return b.String()
}

// renderError is served when the background warmup failed.
func renderError(repo string, pr int, title, msg string) string {
	var b strings.Builder
	pageHead(&b, repo, pr, title)
	if title != "" {
		fmt.Fprintf(&b, "<h1>%s</h1>", esc(title))
	}
	fmt.Fprintf(&b, "<div class=meta>%s#%d</div></header>", esc(repo), pr)
	fmt.Fprintf(&b, "<div class=wrap><div class=warn><b>Could not build the diff.</b>"+
		"<br>%s</div></div>", esc(msg))
	return b.String()
}

func renderPage(ctx *viewContext, token string) string {
	byNew := map[rowKey][]*thread{}
	byOld := map[rowKey][]*thread{}
	for _, t := range ctx.InlineThreads {
		key := rootKey(t)
		if t.root.placeSide == "old" {
			byOld[key] = append(byOld[key], t)
		} else {
			byNew[key] = append(byNew[key], t)
		}
	}

	var b strings.Builder
	pageHead(&b, ctx.Repo, ctx.PR, ctx.Title)
	pr := prURL(ctx.Host, ctx.Repo, ctx.PR)
	fmt.Fprintf(&b, "<h1><a href=\"%s\" target=_blank rel=noopener>%s</a></h1>",
		esc(pr), esc(ctx.Title))
	span := fmt.Sprintf("%s &rarr; %s",
		commitLink(ctx.Host, ctx.Repo, ctx.HeadT, 12),
		commitLink(ctx.Host, ctx.Repo, ctx.HeadNow, 12))
	if ctx.FullBase {
		span = fmt.Sprintf("full PR &rarr; %s",
			commitLink(ctx.Host, ctx.Repo, ctx.HeadNow, 12))
	}
	fmt.Fprintf(&b, "<div class=meta>"+
		"<a href=\"%s\" target=_blank rel=noopener>%s#%d</a> &nbsp;|&nbsp; "+
		"%s &nbsp;|&nbsp; branch base %s &rarr; %s</div>",
		esc(pr), esc(ctx.Repo), ctx.PR, span,
		commitLink(ctx.Host, ctx.Repo, ctx.BaseT, 12),
		commitLink(ctx.Host, ctx.Repo, ctx.BaseNow, 12))
	b.WriteString(renderPicker(ctx))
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
	if len(ctx.Files) > 0 {
		tree := buildFileTree(ctx.Files, ctx.Counts)
		b.WriteString("<input class=filter id=filter type=text " +
			"placeholder=\"Filter files...\" autocomplete=off spellcheck=false>")
		b.WriteString("<div class=tree>")
		renderTree(&b, tree, 0)
		b.WriteString("</div>")
	}
	b.WriteString("</nav><div class=divider id=divider></div><main>")

	if len(ctx.Files) == 0 {
		note := ""
		if ctx.NewCommits != "" && ctx.NewCommits != "0" {
			note = fmt.Sprintf("<br>The base moved by %s commit(s), but the "+
				"content is unchanged.", esc(ctx.NewCommits))
		}
		fmt.Fprintf(&b, "<div class=empty><b>No changes between the selected "+
			"versions.</b>%s</div>", note)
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
		// Threads whose file is shown but whose line is not in a rendered hunk
		// sit above the code, the way Graphite shows stale threads.
		if ths := ctx.FileThreads[i]; len(ths) > 0 {
			b.WriteString("<div class=fthreads>")
			for _, t := range ths {
				b.WriteString(threadBox(t, ctx.Host, ctx.Repo, false))
			}
			b.WriteString("</div>")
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
				here := append([]*thread{}, byNew[rowKey{f.Path, l.New}]...)
				if l.Kind == "del" {
					here = append(here, byOld[rowKey{left, l.Old}]...)
				}
				for _, t := range here {
					b.WriteString(threadRow(t, ctx.Host, ctx.Repo))
				}
			}
			b.WriteString("</table>")
		}
		b.WriteString("</div></div>")
	}

	if len(ctx.MarginThreads) > 0 {
		fmt.Fprintf(&b, "<div class=margin><b>%d thread(s) on files not in "+
			"this view</b> <span class=meta>(the commented file has no changes "+
			"since your last review)</span>", len(ctx.MarginThreads))
		for _, t := range ctx.MarginThreads {
			b.WriteString(threadBox(t, ctx.Host, ctx.Repo, true))
		}
		b.WriteString("</div>")
	}

	// These are server hex / validated SHAs / the "base" sentinel today, but
	// emit them as JSON literals so the script cannot break out even if a
	// future change let an unvalidated value through.
	selBase := ctx.HeadT
	if ctx.FullBase {
		selBase = fullBaseRef
	}
	b.WriteString("<div id=spinner class=spinner><div class=spin></div></div>")
	fmt.Fprintf(&b, "</main></div><script>var IDIFF_TOKEN=%s;"+
		"var IDIFF_BASE=%s;var IDIFF_TARGET=%s;\n%s</script>",
		jsString(token), jsString(selBase), jsString(ctx.HeadNow), jsText)
	return b.String()
}

// jsString renders s as a safe JS string literal. encoding/json escapes "<",
// ">", and "&" to \uXXXX by default, so a value containing "</script>" cannot
// close the block.
func jsString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
