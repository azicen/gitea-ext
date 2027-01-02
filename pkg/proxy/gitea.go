package proxy

import (
	"bytes"
	"html"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var dispatch = regexp.MustCompile(`^/([^/]+)/([^/]+)/dispatch(?:/([^/]*))?/?$`)
var reserved = regexp.MustCompile(`(?i)^(api|assets|avatars|user|admin|org|repo|explore|notifications|milestones|issues|pulls|_ext|swagger|robots\.txt|favicon\.ico)$`)
var bodyEnd = regexp.MustCompile(`(?i)</body>`)

func wantsHTML(r *http.Request) bool {
	p := r.URL.Path
	return strings.Contains(strings.ToLower(strings.Join(r.Header.Values("Accept"), ",")), "text/html") &&
		!strings.HasPrefix(p, "/api/") && !strings.HasPrefix(p, "/assets/") && !strings.HasPrefix(p, "/attachments/") &&
		!strings.Contains(p, ".git/") && !strings.Contains(p, "git-upload-pack") && !strings.Contains(p, "git-receive-pack")
}

func NewGitea(rawURL, base string) http.Handler {
	target, err := url.Parse(rawURL)
	if err != nil || target.Host == "" {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "Invalid Gitea upstream", 502) })
	}
	// Prevent the transport from silently adding gzip back to HTML requests.
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DisableCompression = true
	src := html.EscapeString(strings.TrimRight(base, "/") + "/embed.js")
	script := []byte(`<script src="` + src + `" defer></script>`)
	existing := regexp.MustCompile(`(?i)<script\b[^>]*\ssrc\s*=\s*["']` + regexp.QuoteMeta(src) + `["']`)
	return &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(p *httputil.ProxyRequest) {
			r := p.In
			if r.Method == "GET" || r.Method == "HEAD" {
				if m := dispatch.FindStringSubmatch(r.URL.Path); m != nil && !reserved.MatchString(m[1]) {
					p.Out.URL.Path = "/" + m[1] + "/" + m[2] + "/issues"
					p.Out.URL.RawPath = ""
				}
			}
			p.SetURL(target)
			p.Out.Host = r.Host
			p.Out.Header["X-Forwarded-For"] = r.Header.Values("X-Forwarded-For")
			p.SetXForwarded()
			for _, key := range []string{"X-Forwarded-Host", "X-Forwarded-Proto"} {
				if v := r.Header.Values(key); len(v) > 0 {
					p.Out.Header[key] = v
				}
			}
			if wantsHTML(r) {
				p.Out.Header.Del("Accept-Encoding")
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			if resp.StatusCode != http.StatusOK || resp.Request.Method == "HEAD" || !strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "text/html") || resp.Header.Get("Content-Encoding") != "" {
				return nil
			}
			defer resp.Body.Close()
			data, err := io.ReadAll(resp.Body)
			if err != nil {
				return err
			}
			if end := bodyEnd.FindIndex(data); end != nil && !existing.Match(data) {
				data = bytes.Join([][]byte{data[:end[0]], script, data[end[0]:]}, nil)
				resp.Header.Del("ETag")
				resp.ContentLength = int64(len(data))
				resp.Header.Set("Content-Length", strconv.Itoa(len(data)))
			}
			resp.Body = io.NopCloser(bytes.NewReader(data))
			return nil
		},
	}
}
