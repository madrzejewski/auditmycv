package api

import (
	"bytes"
	"embed"
	"encoding/xml"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"time"
)

//go:embed templates/*
var templateFS embed.FS

var shareTmpl = template.Must(template.ParseFS(templateFS, "templates/share.html"))

// handleSharePage renders a shared report as plain HTML: readable by search
// engines and link previews without JavaScript. Everything is escaped by
// html/template; the content was already stripped of contact details. The
// language is the reader's: ?lang=fr|en, else the browser's.
func (s *Server) handleSharePage(w http.ResponseWriter, r *http.Request) {
	t := shareTexts[siteLang(r)]
	slug := r.PathValue("slug")
	sc, err := s.store.ScanBySlug(r.Context(), slug)
	if err != nil {
		w.Header().Set("X-Robots-Tag", "noindex")
		http.Error(w, t.NotFound, http.StatusNotFound)
		return
	}
	pv := s.publicScan(sc, t)
	if pv == nil {
		http.NotFound(w, r)
		return
	}
	s.store.CountShareView(r.Context(), slug)

	title := fmt.Sprintf(t.Title, pv.Score)
	if pv.Headline != "" {
		title = fmt.Sprintf(t.TitleWith, pv.Headline, pv.Score)
	}
	var buf bytes.Buffer
	err = shareTmpl.Execute(&buf, map[string]any{
		"T": t, "Title": title, "Description": fmt.Sprintf(t.Description, pv.Score), "R": pv, "Home": s.cfg.PublicURL,
		"Date": pv.SharedAt.Format(t.DateFormat),
	})
	if err != nil {
		s.log.Error("share template", "err", err)
		http.Error(w, "Internal error.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Language", t.Lang)
	w.Header().Set("Vary", "Accept-Language")
	if pv.NoIndex {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	}
	w.Header().Set("Cache-Control", "public, max-age=300")
	_, _ = w.Write(buf.Bytes())
}

var shareCSS, _ = fs.ReadFile(templateFS, "templates/share.css")

func handleShareCSS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = w.Write(shareCSS)
}

// handleSitemap lists the public shared reports. The website's own pages are
// in its sitemap (web/, sitemap-index.xml), which robots.txt points to as well.
func (s *Server) handleSitemap(w http.ResponseWriter, r *http.Request) {
	type url struct {
		Loc     string `xml:"loc"`
		LastMod string `xml:"lastmod,omitempty"`
	}
	type urlset struct {
		XMLName xml.Name `xml:"urlset"`
		NS      string   `xml:"xmlns,attr"`
		URLs    []url    `xml:"url"`
	}
	set := urlset{NS: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	rows, err := s.store.Pool.Query(r.Context(),
		`SELECT share_slug, shared_at FROM scans WHERE share_slug IS NOT NULL
		  AND NOT coalesce((ai_cv->>'injection_detected')::boolean, false)
		  AND NOT coalesce((ai_job->>'injection_detected')::boolean, false)
		ORDER BY shared_at DESC LIMIT 45000`)
	if err == nil {
		for rows.Next() {
			var slug string
			var at time.Time
			if rows.Scan(&slug, &at) == nil {
				set.URLs = append(set.URLs, url{Loc: s.cfg.PublicURL + "/r/" + slug, LastMod: at.Format("2006-01-02")})
			}
		}
		rows.Close()
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(set)
}
