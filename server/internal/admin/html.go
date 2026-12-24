package admin

import (
	"fmt"
	stdhtml "html"
	"net/http"
	"net/url"
	"strings"
)

// html is markup that is safe to send. Only h makes it out of other text, and h escapes
// everything that isn't html already, so no value can break out of its place.
type html string

func h(format string, args ...any) html {
	safe := make([]any, len(args))
	for i, arg := range args {
		switch arg := arg.(type) {
		case html:
			safe[i] = string(arg)
		case int, int64:
			safe[i] = arg
		default:
			safe[i] = stdhtml.EscapeString(fmt.Sprint(arg))
		}
	}
	return html(fmt.Sprintf(format, safe...))
}

type builder struct{ strings.Builder }

func (b *builder) add(format string, args ...any) { b.WriteString(string(h(format, args...))) }
func (b *builder) html() html                     { return html(b.String()) }

// when is the markup, or nothing.
func when(yes bool, markup html) html {
	if yes {
		return markup
	}
	return ""
}

func errorBox(problem string) html {
	return when(problem != "", h(`<p class="error" role="alert">%s</p>`, problem))
}

type crumb struct{ label, url string }

func (r *request) page(status int, title string, body html, crumbs ...crumb) {
	var b builder
	b.add(`<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><title>%s | PWB administration</title>
<meta name="viewport" content="width=device-width, initial-scale=1"><meta name="robots" content="noindex">
<link rel="stylesheet" href="/admin/style.css"><script src="/admin/admin.js"></script></head><body>`, title)
	if r.user != nil {
		b.add(`<header><a class="brand" href="/admin/">PWB administration</a><span class="grow"></span><span class="who">%s</span>
<a href="/api/v1/swagger/">API docs</a><a href="/admin/password_change/">Change password</a>
<form method="post" action="/admin/logout/"><button class="link">Log out</button></form></header><div class="shell"><nav>%s</nav><main>`, r.user.Email, r.menu())
		if len(crumbs) > 0 {
			b.add(`<p class="crumbs"><a href="/admin/">Home</a>`)
			for _, c := range crumbs {
				b.add(` › <a href="%s">%s</a>`, c.url, c.label)
			}
			b.add(` › %s</p>`, title)
		}
		if done, err := r.Cookie("admin_done"); err == nil && done.Value != "" {
			if text, err := url.QueryUnescape(done.Value); err == nil {
				b.add(`<p class="done" role="status">%s</p>`, text)
			}
			r.cookie("admin_done", "", -1)
		}
	} else {
		b.add(`<div class="shell"><main>`)
	}
	b.add(`%s</main></div></body></html>`, body)
	r.w.Header().Set("Content-Type", "text/html; charset=utf-8")
	r.w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = r.w.Write([]byte(b.String()))
	}
}

// done shows a message on the next page.
func (r *request) done(text string) { r.cookie("admin_done", url.QueryEscape(text), 60) }

func (r *request) message(status int, title, text string) {
	r.page(status, title, h(`<div class="card"><h1>%s</h1><p>%s</p><p><a href="/admin/">Home</a></p></div>`, title, text))
}

// menu lists what this person may see.
func (r *request) menu() html {
	var b builder
	section := ""
	for _, m := range models {
		if !r.can("view", m) && !r.can("add", m) {
			continue
		}
		if m.section != section {
			section = m.section
			b.add(`<h2>%s</h2>`, section)
		}
		b.add(`<div class="entry"><a href="%s"%s>%s</a>%s</div>`, m.url(), when(strings.HasPrefix(r.URL.Path, m.url()), ` aria-current="page"`), m.plural,
			when(r.can("add", m), h(`<a class="plus" href="%sadd/" title="Add" aria-label="Add: %s">+</a>`, m.url(), m.single)))
	}
	if section == "" {
		return `<p>You don’t have permission to view or edit anything.</p>`
	}
	return b.html()
}

func (r *request) index() error {
	var b builder
	b.add(`<h1>Site administration</h1><div class="card"><h2>Recent actions</h2>`)
	if err := r.entries(&b, true, `l.user_id = $1 ORDER BY l.action_time DESC, l.id DESC LIMIT 10`, r.user.ID); err != nil {
		return err
	}
	b.add(`</div>`)
	r.page(http.StatusOK, "Site administration", b.html())
	return nil
}
