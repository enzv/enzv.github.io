package main

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type renderCase struct {
	Name  string
	Input string
	Body  string
	Title string
}

type rssParseResult struct {
	Channel struct {
		Title       string `xml:"title"`
		Link        string `xml:"link"`
		Description string `xml:"description"`
		Items       []struct {
			Title       string `xml:"title"`
			Link        string `xml:"link"`
			GUID        string `xml:"guid"`
			PubDate     string `xml:"pubDate"`
			Description string `xml:"description"`
		} `xml:"item"`
	} `xml:"channel"`
}

type sitemapParseResult struct {
	URLs []struct {
		Loc     string `xml:"loc"`
		Lastmod string `xml:"lastmod"`
	} `xml:"url"`
}

type testSite struct {
	contentDir   string
	staticDir    string
	templatesDir string
	outputDir    string
	newerTime    time.Time
	olderTime    time.Time
}

func TestRenderGodoc(t *testing.T) {
	cases := []renderCase{
		{
			Name:  "new style heading",
			Input: "# Heading\n\nParagraph.\n",
			Body:  "<h1>Heading</h1>\n<p>Paragraph.\n",
			Title: "Heading",
		},
		{
			Name:  "old style heading",
			Input: "Intro.\n\nSection\n\nMore.\n",
			Body:  "<p>Intro.\n<h1>Section</h1>\n<p>More.\n",
			Title: "Section",
		},
		{
			Name:  "paragraphs",
			Input: "Hello\n\nWorld\n",
			Body:  "<p>Hello\n<p>World\n",
		},
		{
			Name:  "list",
			Input: "Items:\n\n - First item\n - Second item\n",
			Body:  "<p>Items:\n<ul>\n<li>First item\n<li>Second item\n</ul>\n",
		},
		{
			Name:  "numbered list",
			Input: "Steps:\n\n 1. First\n 2. Second\n",
			Body:  "<p>Steps:\n<ol>\n<li>First\n<li>Second\n</ol>\n",
		},
		{
			Name:  "code block",
			Input: "Code:\n\n    go test ./...\n",
			Body:  "<p>Code:\n<pre>go test ./...\n</pre>\n",
		},
		{
			Name:  "autolink",
			Input: "See https://example.com/.\n",
			Body:  "<p>See <a href=\"https://example.com/\">https://example.com/</a>.\n",
		},
		{
			Name:  "link definition",
			Input: "See [Example].\n\n[Example]: https://example.com/\n",
			Body:  "<p>See <a href=\"https://example.com/\">Example</a>.\n",
		},
		{
			Name:  "internal link definition",
			Input: "See [Post].\n\n[Post]: /posts/2026-06-27-text-in-html-out/\n",
			Body:  "<p>See <a href=\"/posts/2026-06-27-text-in-html-out/\">Post</a>.\n",
		},
		{
			Name:  "raw html is escaped",
			Input: "Literal <b>x</b>.\n",
			Body:  "<p>Literal &lt;b&gt;x&lt;/b&gt;.\n",
		},
		{
			Name:  "raw block passes through unchanged",
			Input: "Before.\n\n<raw>\n<div class=\"note\">\ntrusted html\n</div>\n</raw>\n\nAfter.\n",
			Body:  "<p>Before.\n<div class=\"note\">\ntrusted html\n</div>\n<p>After.\n",
		},
		{
			Name:  "metadata like lines render as text",
			Input: "title: hello\ndate: 2026-06-27\n",
			Body:  "<p>title: hello\ndate: 2026-06-27\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			body, title, err := renderGodoc(tc.Input)
			if err != nil {
				t.Fatalf("renderGodoc(%q) error: %v", tc.Input, err)
			}
			if body != tc.Body {
				t.Fatalf("renderGodoc(%q) body:\n got: %q\nwant: %q", tc.Input, body, tc.Body)
			}
			if title != tc.Title {
				t.Fatalf("renderGodoc(%q) title: got %q want %q", tc.Input, title, tc.Title)
			}
		})
	}
}

func TestRenderGodocRejectsBrokenRawBlock(t *testing.T) {
	_, _, err := renderGodoc("Before.\n\n<raw>\n<div>\n")
	if err == nil || !strings.Contains(err.Error(), "unclosed <raw> block") {
		t.Fatalf("want unclosed raw block error, got %v", err)
	}
}

func TestBuildSiteOutputs(t *testing.T) {
	site := newTestSite(t)

	if err := buildSite(site.contentDir, site.staticDir, site.templatesDir, site.outputDir); err != nil {
		t.Fatalf("buildSite: %v", err)
	}

	newerHTML := readTestFile(t, filepath.Join(site.outputDir, "posts", "2026-06-27-newer", "index.html"))
	if !strings.Contains(newerHTML, "<h1>Newer</h1>\n<p>post body\n") {
		t.Fatalf("newer.html content: %q", newerHTML)
	}

	noteHTML := readTestFile(t, filepath.Join(site.outputDir, "notes", "note", "index.html"))
	if !strings.Contains(noteHTML, "<h1>Note</h1>\n") {
		t.Fatalf("note.html content: %q", noteHTML)
	}

	styleCSS := readTestFile(t, filepath.Join(site.outputDir, "style.css"))
	if styleCSS != "body{}\n" {
		t.Fatalf("style.css content: got %q want %q", styleCSS, "body{}\n")
	}

	blob := readTestFile(t, filepath.Join(site.outputDir, "files", "blob.bin"))
	if blob != "blob" {
		t.Fatalf("blob.bin content: got %q want %q", blob, "blob")
	}

	postImage := readTestFile(t, filepath.Join(site.outputDir, "posts", "image.png"))
	if postImage != "png" {
		t.Fatalf("posts/image.png content: got %q want %q", postImage, "png")
	}

	notesText := readTestFile(t, filepath.Join(site.outputDir, "notes.txt"))
	if notesText != "plain text\n" {
		t.Fatalf("notes.txt content: got %q want %q", notesText, "plain text\n")
	}

	legacyMarkdown := readTestFile(t, filepath.Join(site.outputDir, "legacy.md"))
	if legacyMarkdown != "# legacy\n" {
		t.Fatalf("legacy.md content: got %q want %q", legacyMarkdown, "# legacy\n")
	}

	fileST := readTestFile(t, filepath.Join(site.outputDir, "file.st"))
	if fileST != "legacy st\n" {
		t.Fatalf("file.st content: got %q want %q", fileST, "legacy st\n")
	}

	if !strings.Contains(newerHTML, "Newer|/posts/2026-06-27-newer/|2026-06-27|"+siteTitle+"|"+siteDescription) {
		t.Fatalf("newer.html should contain Title, Path, Date, SiteTitle, and SiteDescription in template header: %q", newerHTML)
	}
	if !strings.Contains(newerHTML, runtime.Version()) {
		t.Fatalf("newer.html should contain GoVersion %q: %q", runtime.Version(), newerHTML)
	}
	if strings.Contains(newerHTML, "id=\"nav\"") {
		t.Fatalf("newer.html should not contain section nav markup: %q", newerHTML)
	}
}

func TestIndexPageListsSiblingPages(t *testing.T) {
	root := t.TempDir()
	contentDir := filepath.Join(root, "content")
	staticDir := filepath.Join(root, "static")
	templatesDir := filepath.Join(root, "templates")
	outputDir := filepath.Join(root, "public")

	alphaTime := time.Date(2026, 6, 27, 10, 0, 0, 0, time.FixedZone("PET", -5*60*60))
	sameTime := alphaTime
	betaTime := time.Date(2026, 6, 20, 9, 0, 0, 0, time.FixedZone("PET", -5*60*60))
	indexTime := time.Date(2026, 6, 10, 8, 0, 0, 0, time.FixedZone("PET", -5*60*60))

	writeTestFile(t, filepath.Join(contentDir, "listing", "index.godoc"), "# listing\n\nintro\n")
	writeTestFile(t, filepath.Join(contentDir, "listing", "alpha.godoc"), "# Alpha\n")
	writeTestFile(t, filepath.Join(contentDir, "listing", "noheading.godoc"), "plain body\n")
	writeTestFile(t, filepath.Join(contentDir, "listing", "beta.godoc"), "Intro.\n\nBeta\n\nrest\n")
	writeTestFile(t, filepath.Join(contentDir, "listing", "c.txt"), "ignored\n")
	writeTestFile(t, filepath.Join(contentDir, "listing", "old", "deep.godoc"), "# Deep\n")
	writeTestFile(t, filepath.Join(contentDir, "plain.godoc"), "# Plain\n")
	writeTestFile(t, filepath.Join(staticDir, "style.css"), "body{}\n")
	writeTestFile(t, filepath.Join(templatesDir, "base.html"), "<!doctype html>\n<html><body>{{.Body}}<footer>{{.Path}}|{{.GoVersion}}</footer></body></html>\n")
	writeTestFile(t, filepath.Join(templatesDir, "page.html"), "<article data-template=\"page\">{{.Body}}</article>\n")
	writeTestFile(t, filepath.Join(templatesDir, "index.html"), "<article data-template=\"index\">{{.Body}}{{if .Pages}}<ul>{{range .Pages}}<li>{{.Date}} {{.Path}} {{.Title}}</li>{{end}}</ul>{{end}}</article>\n")

	setModTime(t, filepath.Join(contentDir, "listing", "index.godoc"), indexTime)
	setModTime(t, filepath.Join(contentDir, "listing", "alpha.godoc"), alphaTime)
	setModTime(t, filepath.Join(contentDir, "listing", "noheading.godoc"), sameTime)
	setModTime(t, filepath.Join(contentDir, "listing", "beta.godoc"), betaTime)
	setModTime(t, filepath.Join(contentDir, "listing", "old", "deep.godoc"), betaTime)

	if err := buildSite(contentDir, staticDir, templatesDir, outputDir); err != nil {
		t.Fatalf("buildSite: %v", err)
	}

	indexHTML := readTestFile(t, filepath.Join(outputDir, "listing", "index.html"))
	if !strings.Contains(indexHTML, "data-template=\"index\"") {
		t.Fatalf("index.godoc should use templates/index.html: %q", indexHTML)
	}
	if strings.Contains(indexHTML, "/listing/index.html") {
		t.Fatalf(".Pages should exclude index.godoc itself: %q", indexHTML)
	}
	if strings.Contains(indexHTML, "c.txt") {
		t.Fatalf(".Pages should exclude non-.godoc files: %q", indexHTML)
	}
	if strings.Contains(indexHTML, "/listing/old/deep.html") {
		t.Fatalf(".Pages should not recurse into child directories: %q", indexHTML)
	}
	if !strings.Contains(indexHTML, "2026-06-27 /listing/alpha/ Alpha") {
		t.Fatalf(".Pages should include heading-derived title/path/date for alpha.godoc: %q", indexHTML)
	}
	if !strings.Contains(indexHTML, "2026-06-27 /listing/noheading/ noheading") {
		t.Fatalf(".Pages should fall back to filename when no heading exists: %q", indexHTML)
	}
	if !strings.Contains(indexHTML, "2026-06-20 /listing/beta/ Beta") {
		t.Fatalf(".Pages should include heading-derived title/path/date for beta.godoc: %q", indexHTML)
	}

	alphaPos := strings.Index(indexHTML, "/listing/alpha/ Alpha")
	noheadingPos := strings.Index(indexHTML, "/listing/noheading/ noheading")
	betaPos := strings.Index(indexHTML, "/listing/beta/ Beta")
	if alphaPos < 0 || noheadingPos < 0 || betaPos < 0 {
		t.Fatalf("expected listed sibling pages in index output: %q", indexHTML)
	}
	if !(alphaPos < noheadingPos && noheadingPos < betaPos) {
		t.Fatalf(".Pages should sort newest first and break ties by path ascending: %q", indexHTML)
	}

	plainHTML := readTestFile(t, filepath.Join(outputDir, "plain", "index.html"))
	if !strings.Contains(plainHTML, "data-template=\"page\"") {
		t.Fatalf("normal pages should use templates/page.html: %q", plainHTML)
	}
}

func TestBuildSiteRSS(t *testing.T) {
	site := newTestSite(t)

	if err := buildSite(site.contentDir, site.staticDir, site.templatesDir, site.outputDir); err != nil {
		t.Fatalf("buildSite: %v", err)
	}

	rssPath := filepath.Join(site.outputDir, "rss.xml")
	rssData, err := os.ReadFile(rssPath)
	if err != nil {
		t.Fatalf("read rss.xml: %v", err)
	}

	var feed rssParseResult
	if err := xml.Unmarshal(rssData, &feed); err != nil {
		t.Fatalf("parse rss.xml: %v", err)
	}

	if feed.Channel.Title != siteTitle {
		t.Fatalf("rss channel title: got %q want %q", feed.Channel.Title, siteTitle)
	}
	if feed.Channel.Link != strings.TrimRight(siteURL, "/")+"/" {
		t.Fatalf("rss channel link: got %q want %q", feed.Channel.Link, strings.TrimRight(siteURL, "/")+"/")
	}
	if feed.Channel.Description != siteDescription {
		t.Fatalf("rss channel description: got %q want %q", feed.Channel.Description, siteDescription)
	}

	if len(feed.Channel.Items) != 2 {
		t.Fatalf("rss item count: got %d want %d", len(feed.Channel.Items), 2)
	}

	newer := feed.Channel.Items[0]
	older := feed.Channel.Items[1]

	if newer.Title != "Newer" {
		t.Fatalf("newest rss item title: got %q want %q", newer.Title, "Newer")
	}
	if older.Title != "Older" {
		t.Fatalf("older rss item title: got %q want %q", older.Title, "Older")
	}

	wantNewerLink := strings.TrimRight(siteURL, "/") + "/posts/2026-06-27-newer/"
	if newer.Link != wantNewerLink {
		t.Fatalf("newest rss item link: got %q want %q", newer.Link, wantNewerLink)
	}
	if newer.GUID != newer.Link {
		t.Fatalf("newest rss item guid: got %q want %q", newer.GUID, newer.Link)
	}

	wantOlderLink := strings.TrimRight(siteURL, "/") + "/posts/2026-06-20-older/"
	if older.Link != wantOlderLink {
		t.Fatalf("older rss item link: got %q want %q", older.Link, wantOlderLink)
	}

	wantNewerPubDate := time.Date(2026, 6, 27, 0, 0, 0, 0, site.newerTime.Location()).Format(time.RFC1123Z)
	if newer.PubDate != wantNewerPubDate {
		t.Fatalf("newest rss item pubDate: got %q want %q", newer.PubDate, wantNewerPubDate)
	}
	wantOlderPubDate := time.Date(2026, 6, 20, 0, 0, 0, 0, site.olderTime.Location()).Format(time.RFC1123Z)
	if older.PubDate != wantOlderPubDate {
		t.Fatalf("older rss item pubDate: got %q want %q", older.PubDate, wantOlderPubDate)
	}

	if !strings.Contains(string(rssData), "<description>&lt;h1&gt;Newer&lt;/h1&gt;") {
		t.Fatalf("rss description should escape rendered HTML: %q", string(rssData))
	}

	if strings.Contains(string(rssData), strings.TrimRight(siteURL, "/")+"/index.html") {
		t.Fatalf("rss should exclude content/index.godoc: %q", string(rssData))
	}
	if strings.Contains(string(rssData), strings.TrimRight(siteURL, "/")+"/about/") {
		t.Fatalf("rss should exclude content/about.godoc: %q", string(rssData))
	}
	if strings.Contains(string(rssData), strings.TrimRight(siteURL, "/")+"/notes/note/") {
		t.Fatalf("rss should exclude files outside content/posts: %q", string(rssData))
	}
	if strings.Contains(string(rssData), "blob.bin") || strings.Contains(string(rssData), "image.png") {
		t.Fatalf("rss should exclude non-markup files: %q", string(rssData))
	}
	if strings.Contains(string(rssData), "posts/ignored.txt") || strings.Contains(string(rssData), "posts/ignored.md") || strings.Contains(string(rssData), "posts/ignored.st") {
		t.Fatalf("rss should include only .godoc posts: %q", string(rssData))
	}
}

func TestBuildSiteDeterministic(t *testing.T) {
	site := newTestSite(t)

	if err := buildSite(site.contentDir, site.staticDir, site.templatesDir, site.outputDir); err != nil {
		t.Fatalf("first buildSite: %v", err)
	}

	firstRSS := readTestFile(t, filepath.Join(site.outputDir, "rss.xml"))
	firstHTML := readTestFile(t, filepath.Join(site.outputDir, "posts", "2026-06-27-newer", "index.html"))

	if err := buildSite(site.contentDir, site.staticDir, site.templatesDir, site.outputDir); err != nil {
		t.Fatalf("second buildSite: %v", err)
	}

	secondRSS := readTestFile(t, filepath.Join(site.outputDir, "rss.xml"))
	secondHTML := readTestFile(t, filepath.Join(site.outputDir, "posts", "2026-06-27-newer", "index.html"))

	if firstRSS != secondRSS {
		t.Fatalf("rss.xml changed between builds:\nfirst:\n%s\nsecond:\n%s", firstRSS, secondRSS)
	}
	if firstHTML != secondHTML {
		t.Fatalf("newer.html changed between builds:\nfirst:\n%s\nsecond:\n%s", firstHTML, secondHTML)
	}
}

func TestBuildSiteWritesSitemap(t *testing.T) {
	site := newTestSite(t)

	if err := buildSite(site.contentDir, site.staticDir, site.templatesDir, site.outputDir); err != nil {
		t.Fatalf("buildSite: %v", err)
	}

	sitemapPath := filepath.Join(site.outputDir, "sitemap.xml")
	sitemapData, err := os.ReadFile(sitemapPath)
	if err != nil {
		t.Fatalf("read sitemap.xml: %v", err)
	}

	var sitemap sitemapParseResult
	if err := xml.Unmarshal(sitemapData, &sitemap); err != nil {
		t.Fatalf("parse sitemap.xml: %v", err)
	}

	if len(sitemap.URLs) != 5 {
		t.Fatalf("sitemap url count: got %d want %d", len(sitemap.URLs), 5)
	}

	gotLocs := make([]string, 0, len(sitemap.URLs))
	gotLastmod := make(map[string]string, len(sitemap.URLs))
	for _, url := range sitemap.URLs {
		gotLocs = append(gotLocs, url.Loc)
		gotLastmod[url.Loc] = url.Lastmod
	}

	base := strings.TrimRight(siteURL, "/")
	wantLocs := []string{
		base + "/",
		base + "/about/",
		base + "/notes/note/",
		base + "/posts/2026-06-20-older/",
		base + "/posts/2026-06-27-newer/",
	}

	if strings.Join(gotLocs, "\n") != strings.Join(wantLocs, "\n") {
		t.Fatalf("sitemap locs:\n got: %q\nwant: %q", gotLocs, wantLocs)
	}

	if gotLastmod[base+"/"] != site.newerTime.Format("2006-01-02") {
		t.Fatalf("sitemap lastmod for root: got %q want %q", gotLastmod[base+"/"], site.newerTime.Format("2006-01-02"))
	}
	if gotLastmod[base+"/posts/2026-06-27-newer/"] != "2026-06-27" {
		t.Fatalf("sitemap lastmod for newer: got %q want %q", gotLastmod[base+"/posts/2026-06-27-newer/"], "2026-06-27")
	}
	if gotLastmod[base+"/posts/2026-06-20-older/"] != "2026-06-20" {
		t.Fatalf("sitemap lastmod for older: got %q want %q", gotLastmod[base+"/posts/2026-06-20-older/"], "2026-06-20")
	}

	if strings.Contains(string(sitemapData), "notes.txt") || strings.Contains(string(sitemapData), "legacy.md") || strings.Contains(string(sitemapData), "file.st") {
		t.Fatalf("sitemap should exclude non-.godoc content files: %q", string(sitemapData))
	}
	if strings.Contains(string(sitemapData), "style.css") || strings.Contains(string(sitemapData), "rss.xml") || strings.Contains(string(sitemapData), "sitemap.xml") {
		t.Fatalf("sitemap should exclude static and generated files: %q", string(sitemapData))
	}
}

func TestBuildSiteRejectsInvalidDatePrefix(t *testing.T) {
	root := t.TempDir()
	contentDir := filepath.Join(root, "content")
	staticDir := filepath.Join(root, "static")
	templatesDir := filepath.Join(root, "templates")
	outputDir := filepath.Join(root, "public")

	writeTestFile(t, filepath.Join(contentDir, "posts", "2026-99-99-bad.godoc"), "# Bad\n")
	writeTestFile(t, filepath.Join(staticDir, "style.css"), "body{}\n")
	writeTestFile(t, filepath.Join(templatesDir, "base.html"), "<!doctype html>\n<html><body>{{.Body}}</body></html>\n")

	err := buildSite(contentDir, staticDir, templatesDir, outputDir)
	if err == nil || !strings.Contains(err.Error(), "invalid date prefix") {
		t.Fatalf("want invalid date prefix error, got %v", err)
	}
}

func TestBuildSiteRejectsMissingDatePrefix(t *testing.T) {
	root := t.TempDir()
	contentDir := filepath.Join(root, "content")
	staticDir := filepath.Join(root, "static")
	templatesDir := filepath.Join(root, "templates")
	outputDir := filepath.Join(root, "public")

	writeTestFile(t, filepath.Join(contentDir, "posts", "bad.godoc"), "# Bad\n")
	writeTestFile(t, filepath.Join(staticDir, "style.css"), "body{}\n")
	writeTestFile(t, filepath.Join(templatesDir, "base.html"), "<!doctype html>\n<html><body>{{.Body}}</body></html>\n")

	err := buildSite(contentDir, staticDir, templatesDir, outputDir)
	if err == nil || !strings.Contains(err.Error(), "missing date prefix") {
		t.Fatalf("want missing date prefix error, got %v", err)
	}
}

func newTestSite(t *testing.T) testSite {
	t.Helper()

	root := t.TempDir()
	site := testSite{
		contentDir:   filepath.Join(root, "content"),
		staticDir:    filepath.Join(root, "static"),
		templatesDir: filepath.Join(root, "templates"),
		outputDir:    filepath.Join(root, "public"),
		newerTime:    time.Date(2026, 6, 27, 3, 21, 0, 0, time.FixedZone("PET", -5*60*60)),
		olderTime:    time.Date(2026, 6, 20, 9, 0, 0, 0, time.FixedZone("PET", -5*60*60)),
	}

	writeTestFile(t, filepath.Join(site.contentDir, "posts", "2026-06-27-newer.godoc"), "# Newer\n\npost body\n")
	writeTestFile(t, filepath.Join(site.contentDir, "posts", "2026-06-20-older.godoc"), "# Older\n\nold body\n")
	writeTestFile(t, filepath.Join(site.contentDir, "posts", "ignored.txt"), "ignored text\n")
	writeTestFile(t, filepath.Join(site.contentDir, "posts", "ignored.md"), "# ignored markdown\n")
	writeTestFile(t, filepath.Join(site.contentDir, "posts", "ignored.st"), "ignored st\n")
	writeTestFile(t, filepath.Join(site.contentDir, "posts", "image.png"), "png")
	writeTestFile(t, filepath.Join(site.contentDir, "index.godoc"), "# Home\n")
	writeTestFile(t, filepath.Join(site.contentDir, "about.godoc"), "# About\n")
	writeTestFile(t, filepath.Join(site.contentDir, "notes", "note.godoc"), "# Note\n")
	writeTestFile(t, filepath.Join(site.contentDir, "files", "blob.bin"), "blob")
	writeTestFile(t, filepath.Join(site.contentDir, "notes.txt"), "plain text\n")
	writeTestFile(t, filepath.Join(site.contentDir, "legacy.md"), "# legacy\n")
	writeTestFile(t, filepath.Join(site.contentDir, "file.st"), "legacy st\n")
	writeTestFile(t, filepath.Join(site.staticDir, "style.css"), "body{}\n")
	writeTestFile(t, filepath.Join(site.templatesDir, "base.html"), "<!doctype html>\n<html><body><header>{{.Title}}|{{.Path}}|{{.Date}}|{{.SiteTitle}}|{{.SiteDescription}}</header>{{.Body}}<footer>{{.GoVersion}}</footer></body></html>\n")

	setModTime(t, filepath.Join(site.contentDir, "posts", "2026-06-27-newer.godoc"), site.newerTime)
	setModTime(t, filepath.Join(site.contentDir, "posts", "2026-06-20-older.godoc"), site.olderTime)
	setModTime(t, filepath.Join(site.contentDir, "index.godoc"), site.newerTime)
	setModTime(t, filepath.Join(site.contentDir, "about.godoc"), site.olderTime)
	setModTime(t, filepath.Join(site.contentDir, "notes", "note.godoc"), site.olderTime)

	return site
}

func writeTestFile(t *testing.T, path, body string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %q: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write %q: %v", path, err)
	}
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %q: %v", path, err)
	}
	return string(data)
}

func setModTime(t *testing.T, path string, modTime time.Time) {
	t.Helper()

	if err := os.Chtimes(path, modTime, modTime); err != nil {
		t.Fatalf("chtimes %q: %v", path, err)
	}
}
