// Command gotxt builds a website and refuses to cosplay as infrastructure.
//
// It reads .godoc files from content, copies static files, applies a few
// html/template files from templates, and writes public. That is the job.
// Not a platform. Not a content operating system. Not a YAML shrine with a
// build step and a personality disorder.
//
// A .godoc file is plain text rendered by go/doc/comment. If plain text runs
// out of road, a <raw> block passes trusted HTML straight through, because HTML
// is not contraband and adults may write a figure tag without summoning a
// plugin ecosystem. The first heading becomes the page title. Posts must start
// with a YYYY-MM-DD- filename prefix, and that prefix becomes the page date.
// Non-.godoc files are copied as files, which is what files usually want.
//
// base.html wraps the site. page.html wraps normal pages. index.html wraps
// index.godoc pages. Index pages may list sibling .godoc files through .Pages.
// That is the entire navigation empire. There are no sections, no taxonomies,
// no tags, no categories, no weights, no pagination, no shortcodes, no themes,
// no asset pipeline, and no tiny CMS hiding behind a friendly README.
//
// RSS and sitemap are generated from facts already lying on disk: paths,
// headings, and file times. If your website needs a database to remember what
// a file is called, the problem is not the generator.
//
// Text goes in. HTML comes out. If gotxt starts growing features to impress
// people who measure websites by dependency count, delete code until it becomes
// useful again.
package main

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"go/doc/comment"
	"html/template"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	defaultContentDir   = "content"
	defaultStaticDir    = "static"
	defaultTemplatesDir = "templates"
	defaultOutputDir    = "public"
	siteURL             = "https://enzoventuri.com"
	siteTitle           = "enzoventuri.com"
	siteDescription     = "linux, networking and go"
	internalLinkBase    = "https://gotxt.internal.invalid"
)

type pageData struct {
	Title           string
	Body            template.HTML
	Path            string
	Date            string
	GoVersion       string
	SiteTitle       string
	SiteDescription string
	Pages           []pageLink
}

type pageLink struct {
	Title string
	Path  string
	Date  string
}

type segment struct {
	kind string
	text string
}

type rssItem struct {
	Title       string
	Link        string
	GUID        string
	PubDate     string
	Description string
	modTime     time.Time
}

type rssDocument struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title       string        `xml:"title"`
	Link        string        `xml:"link"`
	Description string        `xml:"description"`
	Items       []rssFeedItem `xml:"item"`
}

type rssFeedItem struct {
	Title       string `xml:"title"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	PubDate     string `xml:"pubDate"`
	Description string `xml:"description"`
}

type sitemapEntry struct {
	Loc     string
	Lastmod string
}

type sitemapDocument struct {
	XMLName xml.Name          `xml:"urlset"`
	Xmlns   string            `xml:"xmlns,attr"`
	URLs    []sitemapURLEntry `xml:"url"`
}

type sitemapURLEntry struct {
	Loc     string `xml:"loc"`
	Lastmod string `xml:"lastmod"`
}

type job struct {
	src    string
	rel    string
	info   os.FileInfo
	render bool
}

func main() {
	if err := buildSite(defaultContentDir, defaultStaticDir, defaultTemplatesDir, defaultOutputDir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("built", defaultOutputDir)
	if os.Getenv("CI") == "true" {
		return
	}
	if err := serveSite(defaultOutputDir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func serveSite(outputDir string) error {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := buildSite(defaultContentDir, defaultStaticDir, defaultTemplatesDir, outputDir); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		http.FileServer(http.Dir(outputDir)).ServeHTTP(w, r)
	})

	fmt.Println("serving http://127.0.0.1:8080")
	return http.ListenAndServe("127.0.0.1:8080", handler)
}

func buildSite(contentDir, staticDir, templatesDir, outputDir string) error {
	if err := os.RemoveAll(outputDir); err != nil {
		return fmt.Errorf("remove output directory %q: %w", outputDir, err)
	}
	if err := os.MkdirAll(outputDir, 0o755); err != nil {
		return fmt.Errorf("create output directory %q: %w", outputDir, err)
	}

	baseTemplate, pageTemplate, indexTemplate, err := loadTemplates(templatesDir)
	if err != nil {
		return err
	}

	jobs, err := collectJobs(contentDir, staticDir, outputDir)
	if err != nil {
		return err
	}

	var rssItems []rssItem
	var sitemapEntries []sitemapEntry
	for _, job := range jobs {
		rssItem, sitemapEntry, err := processJob(outputDir, job, baseTemplate, pageTemplate, indexTemplate)
		if err != nil {
			return err
		}
		if rssItem != nil {
			rssItems = append(rssItems, *rssItem)
		}
		if sitemapEntry != nil {
			sitemapEntries = append(sitemapEntries, *sitemapEntry)
		}
	}

	if err := writeRSS(outputDir, rssItems); err != nil {
		return err
	}
	return writeSitemap(outputDir, sitemapEntries)
}

func collectJobs(contentDir, staticDir, outputDir string) ([]job, error) {
	var jobs []job

	if err := collectStaticJobs(staticDir, outputDir, &jobs); err != nil {
		return nil, err
	}
	if err := collectContentJobs(contentDir, &jobs); err != nil {
		return nil, err
	}

	return jobs, nil
}

func collectStaticJobs(staticDir, outputDir string, jobs *[]job) error {
	info, err := os.Stat(staticDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("stat static directory %q: %w", staticDir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", staticDir)
	}

	return filepath.Walk(staticDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return fmt.Errorf("walk static %q: %w", path, err)
		}

		rel, err := filepath.Rel(staticDir, path)
		if err != nil {
			return fmt.Errorf("resolve static path %q: %w", path, err)
		}

		if info.IsDir() {
			if rel == "." {
				return nil
			}
			dst := filepath.Join(outputDir, rel)
			if err := os.MkdirAll(dst, 0o755); err != nil {
				return fmt.Errorf("create static directory %q: %w", dst, err)
			}
			return nil
		}

		*jobs = append(*jobs, job{
			src:  path,
			rel:  rel,
			info: info,
		})
		return nil
	})
}

func collectContentJobs(contentDir string, jobs *[]job) error {
	info, err := os.Stat(contentDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("stat content directory %q: %w", contentDir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", contentDir)
	}

	return filepath.Walk(contentDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return fmt.Errorf("walk content %q: %w", path, err)
		}
		if info.IsDir() {
			return nil
		}

		rel, err := filepath.Rel(contentDir, path)
		if err != nil {
			return fmt.Errorf("resolve content path %q: %w", path, err)
		}

		*jobs = append(*jobs, job{
			src:    path,
			rel:    rel,
			info:   info,
			render: isGodocFile(path),
		})
		return nil
	})
}

func processJob(outputDir string, job job, baseTemplate, pageTemplate, indexTemplate *template.Template) (*rssItem, *sitemapEntry, error) {
	if !job.render {
		dst := filepath.Join(outputDir, job.rel)
		if err := copyFile(job.src, dst); err != nil {
			return nil, nil, err
		}
		return nil, nil, nil
	}

	rssItem, sitemapEntry, err := buildGodoc(job.src, job.rel, outputDir, job.info, baseTemplate, pageTemplate, indexTemplate)
	if err != nil {
		return nil, nil, err
	}
	return rssItem, sitemapEntry, nil
}

func buildGodoc(path, rel, outputDir string, info os.FileInfo, baseTemplate, pageTemplate, indexTemplate *template.Template) (*rssItem, *sitemapEntry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("read content file %q: %w", path, err)
	}

	bodyHTML, firstHeading, err := renderGodoc(string(data))
	if err != nil {
		return nil, nil, fmt.Errorf("render content file %q: %w", path, err)
	}
	title := pageTitle(firstHeading, path)
	publishedAt, err := publishedAt(path, info.ModTime())
	if err != nil {
		return nil, nil, err
	}
	date := publishedAt.Format("2006-01-02")
	outRel := outputRel(rel)
	urlPath := pagePath(outRel)
	page := pageData{
		Title:           title,
		Body:            template.HTML(bodyHTML),
		Path:            urlPath,
		Date:            date,
		GoVersion:       runtime.Version(),
		SiteTitle:       siteTitle,
		SiteDescription: siteDescription,
	}
	if isIndexFile(path) {
		pages, err := siblingPages(path, rel)
		if err != nil {
			return nil, nil, err
		}
		page.Pages = pages
	}

	pageHTML, err := renderPage(baseTemplate, pageTemplate, indexTemplate, page, rel)
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", path, err)
	}

	dst := filepath.Join(outputDir, outRel)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return nil, nil, fmt.Errorf("create output directory for %q: %w", dst, err)
	}
	if err := os.WriteFile(dst, []byte(pageHTML), 0o644); err != nil {
		return nil, nil, fmt.Errorf("write output file %q: %w", dst, err)
	}

	sitemapEntry := &sitemapEntry{
		Loc:     absoluteURL(page.Path),
		Lastmod: publishedAt.Format("2006-01-02"),
	}

	if !isPostPath(rel) {
		return nil, sitemapEntry, nil
	}

	link := absoluteURL(page.Path)
	return &rssItem{
		Title:       title,
		Link:        link,
		GUID:        link,
		PubDate:     publishedAt.Format(time.RFC1123Z),
		Description: bodyHTML,
		modTime:     publishedAt,
	}, sitemapEntry, nil
}

func pageTitle(firstHeading, path string) string {
	if heading := strings.TrimSpace(firstHeading); heading != "" {
		return heading
	}
	return strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
}

func publishedAt(path string, modTime time.Time) (time.Time, error) {
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if len(base) < len("2006-01-02-") || base[4] != '-' || base[7] != '-' || base[10] != '-' {
		if isPostFile(path) {
			return time.Time{}, fmt.Errorf("missing date prefix in %q", path)
		}
		return modTime, nil
	}

	publishedAt, err := time.ParseInLocation("2006-01-02", base[:10], modTime.Location())
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid date prefix in %q: %w", path, err)
	}
	return publishedAt, nil
}

func isPostFile(path string) bool {
	if isIndexFile(path) {
		return false
	}
	path = filepath.ToSlash(path)
	return path == "posts" || strings.HasPrefix(path, "posts/") || strings.Contains(path, "/posts/")
}

func renderPage(baseTemplate, pageTemplate, indexTemplate *template.Template, page pageData, rel string) (string, error) {
	contentTemplate := pageTemplate
	if isIndexFile(rel) && indexTemplate != nil {
		contentTemplate = indexTemplate
	}
	if contentTemplate != nil {
		var inner bytes.Buffer
		if err := contentTemplate.Execute(&inner, page); err != nil {
			return "", fmt.Errorf("execute content template: %w", err)
		}
		page.Body = template.HTML(inner.String())
	}

	var out bytes.Buffer
	if err := baseTemplate.Execute(&out, page); err != nil {
		return "", fmt.Errorf("execute base template: %w", err)
	}
	return out.String(), nil
}

func loadTemplates(templatesDir string) (*template.Template, *template.Template, *template.Template, error) {
	baseText := defaultBaseTemplate()
	pageText := ""
	indexText := ""

	if data, err := os.ReadFile(filepath.Join(templatesDir, "base.html")); err == nil {
		baseText = string(data)
	} else if err != nil && !os.IsNotExist(err) {
		return nil, nil, nil, fmt.Errorf("read base template: %w", err)
	}

	if data, err := os.ReadFile(filepath.Join(templatesDir, "page.html")); err == nil {
		pageText = string(data)
	} else if err != nil && !os.IsNotExist(err) {
		return nil, nil, nil, fmt.Errorf("read page template: %w", err)
	}

	if data, err := os.ReadFile(filepath.Join(templatesDir, "index.html")); err == nil {
		indexText = string(data)
	} else if err != nil && !os.IsNotExist(err) {
		return nil, nil, nil, fmt.Errorf("read index template: %w", err)
	}

	baseTemplate, err := template.New("base").Parse(baseText)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("parse base template: %w", err)
	}

	var pageTemplate *template.Template
	if pageText != "" {
		pageTemplate, err = template.New("page").Parse(pageText)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("parse page template: %w", err)
		}
	}

	var indexTemplate *template.Template
	if indexText != "" {
		indexTemplate, err = template.New("index").Parse(indexText)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("parse index template: %w", err)
		}
	}

	return baseTemplate, pageTemplate, indexTemplate, nil
}

func defaultBaseTemplate() string {
	return "<!doctype html>\n<html>\n<head>\n<meta charset=\"utf-8\">\n<title>{{.Title}}</title>\n</head>\n<body>\n{{.Body}}\n</body>\n</html>\n"
}

func isIndexFile(path string) bool {
	return filepath.Base(path) == "index.godoc"
}

func siblingPages(path, rel string) ([]pageLink, error) {
	type item struct {
		pageLink
		modTime time.Time
	}

	dirPath := filepath.Dir(path)
	dirRel := filepath.Dir(rel)
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return nil, fmt.Errorf("read content directory %q: %w", dirPath, err)
	}

	var items []item
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if name == "index.godoc" || !isGodocFile(name) {
			continue
		}

		fullPath := filepath.Join(dirPath, name)
		info, err := entry.Info()
		if err != nil {
			return nil, fmt.Errorf("stat sibling page %q: %w", fullPath, err)
		}
		publishedAt, err := publishedAt(fullPath, info.ModTime())
		if err != nil {
			return nil, err
		}

		data, err := os.ReadFile(fullPath)
		if err != nil {
			return nil, fmt.Errorf("read sibling page %q: %w", fullPath, err)
		}

		_, firstHeading, err := renderGodoc(string(data))
		if err != nil {
			return nil, fmt.Errorf("render sibling page %q: %w", fullPath, err)
		}
		siblingRel := filepath.Join(dirRel, name)
		items = append(items, item{
			pageLink: pageLink{
				Title: pageTitle(firstHeading, fullPath),
				Path:  pagePath(outputRel(siblingRel)),
				Date:  publishedAt.Format("2006-01-02"),
			},
			modTime: publishedAt,
		})
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].modTime.Equal(items[j].modTime) {
			return items[i].Path < items[j].Path
		}
		return items[i].modTime.After(items[j].modTime)
	})

	pages := make([]pageLink, 0, len(items))
	for _, item := range items {
		pages = append(pages, item.pageLink)
	}
	return pages, nil
}

func writeRSS(outputDir string, items []rssItem) error {
	sort.Slice(items, func(i, j int) bool {
		return items[i].modTime.After(items[j].modTime)
	})
	if len(items) > 20 {
		items = items[:20]
	}

	feedItems := make([]rssFeedItem, 0, len(items))
	for _, item := range items {
		feedItems = append(feedItems, rssFeedItem{
			Title:       item.Title,
			Link:        item.Link,
			GUID:        item.GUID,
			PubDate:     item.PubDate,
			Description: item.Description,
		})
	}

	doc := rssDocument{
		Version: "2.0",
		Channel: rssChannel{
			Title:       siteTitle,
			Link:        strings.TrimRight(siteURL, "/") + "/",
			Description: siteDescription,
			Items:       feedItems,
		},
	}

	data, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal rss: %w", err)
	}

	path := filepath.Join(outputDir, "rss.xml")
	content := append([]byte(xml.Header), data...)
	content = append(content, '\n')
	if err := os.WriteFile(path, content, 0o644); err != nil {
		return fmt.Errorf("write rss file %q: %w", path, err)
	}
	return nil
}

func writeSitemap(outputDir string, entries []sitemapEntry) error {
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Loc < entries[j].Loc
	})

	urls := make([]sitemapURLEntry, 0, len(entries))
	for _, entry := range entries {
		urls = append(urls, sitemapURLEntry{
			Loc:     entry.Loc,
			Lastmod: entry.Lastmod,
		})
	}

	doc := sitemapDocument{
		Xmlns: "http://www.sitemaps.org/schemas/sitemap/0.9",
		URLs:  urls,
	}

	data, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal sitemap: %w", err)
	}

	path := filepath.Join(outputDir, "sitemap.xml")
	content := append([]byte(xml.Header), data...)
	content = append(content, '\n')
	if err := os.WriteFile(path, content, 0o644); err != nil {
		return fmt.Errorf("write sitemap file %q: %w", path, err)
	}
	return nil
}

func renderGodoc(src string) (string, string, error) {
	src = normalizeNewlines(src)

	segments, err := splitSegments(src)
	if err != nil {
		return "", "", err
	}

	var out strings.Builder
	firstHeading := ""
	var printer comment.Printer
	printer.HeadingLevel = 1
	printer.HeadingID = func(*comment.Heading) string { return "" }

	for _, segment := range segments {
		if segment.kind == "raw" {
			// Raw blocks are an explicit escape hatch for trusted local content.
			out.WriteString(segment.text)
			continue
		}

		var parser comment.Parser
		doc := parser.Parse(rewriteInternalLinkDefs(segment.text))

		if firstHeading == "" {
			for _, block := range doc.Content {
				heading, ok := block.(*comment.Heading)
				if !ok {
					continue
				}
				firstHeading = strings.TrimSpace(textString(heading.Text))
				break
			}
		}

		out.WriteString(restoreInternalLinkDefs(string(printer.HTML(doc))))
	}

	return out.String(), firstHeading, nil
}

func splitSegments(src string) ([]segment, error) {
	lines := strings.SplitAfter(src, "\n")

	var (
		segments []segment
		docBuf   strings.Builder
		rawBuf   strings.Builder
		inRaw    bool
	)

	flushDoc := func() {
		if docBuf.Len() == 0 {
			return
		}
		segments = append(segments, segment{kind: "doc", text: docBuf.String()})
		docBuf.Reset()
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		switch {
		case !inRaw && trimmed == "<raw>":
			flushDoc()
			inRaw = true
		case inRaw && trimmed == "<raw>":
			return nil, fmt.Errorf("nested <raw> block")
		case inRaw && trimmed == "</raw>":
			segments = append(segments, segment{kind: "raw", text: rawBuf.String()})
			rawBuf.Reset()
			inRaw = false
		case inRaw:
			rawBuf.WriteString(line)
		default:
			docBuf.WriteString(line)
		}
	}

	if inRaw {
		return nil, fmt.Errorf("unclosed <raw> block")
	}

	flushDoc()
	return segments, nil
}

func rewriteInternalLinkDefs(src string) string {
	lines := strings.SplitAfter(src, "\n")
	var out strings.Builder
	for _, line := range lines {
		out.WriteString(rewriteInternalLinkDefLine(line))
	}
	return out.String()
}

func rewriteInternalLinkDefLine(line string) string {
	newline := ""
	if strings.HasSuffix(line, "\n") {
		newline = "\n"
		line = strings.TrimSuffix(line, "\n")
	}

	if line == "" || line[0] != '[' {
		return line + newline
	}

	i := strings.Index(line, "]:")
	if i < 0 || i+3 >= len(line) || (line[i+2] != ' ' && line[i+2] != '\t') {
		return line + newline
	}

	url := strings.TrimSpace(line[i+3:])
	if !strings.HasPrefix(url, "/") {
		return line + newline
	}

	return line[:i+3] + internalLinkBase + url + newline
}

func restoreInternalLinkDefs(html string) string {
	return strings.ReplaceAll(html, internalLinkBase, "")
}

func textString(text []comment.Text) string {
	var out strings.Builder
	for _, item := range text {
		switch item := item.(type) {
		case comment.Plain:
			out.WriteString(string(item))
		case comment.Italic:
			out.WriteString(string(item))
		case *comment.Link:
			out.WriteString(textString(item.Text))
		case *comment.DocLink:
			out.WriteString(textString(item.Text))
		}
	}
	return out.String()
}

func normalizeNewlines(src string) string {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	src = strings.ReplaceAll(src, "\r", "\n")
	return src
}

func changeExtToHTML(path string) string {
	ext := filepath.Ext(path)
	return strings.TrimSuffix(path, ext) + ".html"
}

func outputRel(path string) string {
	if filepath.Base(path) == "index.godoc" {
		return changeExtToHTML(path)
	}

	base := strings.TrimSuffix(path, filepath.Ext(path))
	return filepath.Join(base, "index.html")
}

func pagePath(path string) string {
	path = filepath.ToSlash(path)
	if strings.HasSuffix(path, "/index.html") {
		return ensureLeadingSlash(strings.TrimSuffix(path, "index.html"))
	}
	if path == "index.html" {
		return "/"
	}
	return ensureLeadingSlash(path)
}

func isPostPath(path string) bool {
	return strings.HasPrefix(filepath.ToSlash(path), "posts/")
}

func absoluteURL(path string) string {
	return strings.TrimRight(siteURL, "/") + ensureLeadingSlash(filepath.ToSlash(path))
}

func ensureLeadingSlash(path string) string {
	if strings.HasPrefix(path, "/") {
		return path
	}
	return "/" + path
}

func isGodocFile(path string) bool {
	return strings.ToLower(filepath.Ext(path)) == ".godoc"
}

func copyFile(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return fmt.Errorf("read file %q: %w", src, err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("create directory for %q: %w", dst, err)
	}
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		return fmt.Errorf("write file %q: %w", dst, err)
	}
	return nil
}
