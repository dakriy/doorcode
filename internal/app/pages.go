package app

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dakriy/doorcode/internal/auth"
	"github.com/dakriy/doorcode/internal/connector"
	"github.com/dakriy/doorcode/internal/settings"
)

//go:embed ui/templates/*.html
var templateFiles embed.FS

// appCSS is built from ui/tailwind.css by `make ui`; htmx, Swagger UI, and
// FullCalendar are vendored by the same target. apiDocsJS, calendarJS, and
// liveJS are ours.
var (
	//go:embed ui/static/app.css
	appCSS []byte
	//go:embed ui/static/htmx.min.js
	htmxJS []byte
	//go:embed ui/static/swagger-ui/swagger-ui.css
	swaggerCSS []byte
	//go:embed ui/static/swagger-ui/swagger-ui-bundle.js
	swaggerJS []byte
	//go:embed ui/static/api-docs.js
	apiDocsJS []byte
	//go:embed ui/static/fullcalendar/index.global.min.js
	fullCalendarJS []byte
	//go:embed ui/static/calendar.js
	calendarJS []byte
	//go:embed ui/static/live.js
	liveJS []byte
	//go:embed ui/static/search.js
	searchJS []byte
)

const (
	cssType = "text/css; charset=utf-8"
	jsType  = "text/javascript; charset=utf-8"
)

// asset is a static file a page loads. Templates refer to it by name.
type asset struct {
	name        string
	path        string
	contentType string
	content     []byte
}

var assets = []asset{
	{name: "CSS", path: "/static/app.css", contentType: cssType, content: appCSS},
	{name: "HTMX", path: "/static/htmx.min.js", contentType: jsType, content: htmxJS},
	{name: "SwaggerCSS", path: "/static/swagger-ui/swagger-ui.css", contentType: cssType, content: swaggerCSS},
	{name: "SwaggerJS", path: "/static/swagger-ui/swagger-ui-bundle.js", contentType: jsType, content: swaggerJS},
	{name: "APIDocsJS", path: "/static/api-docs.js", contentType: jsType, content: apiDocsJS},
	{name: "FullCalendarJS", path: "/static/fullcalendar/index.global.min.js", contentType: jsType, content: fullCalendarJS},
	{name: "CalendarJS", path: "/static/calendar.js", contentType: jsType, content: calendarJS},
	{name: "LiveJS", path: "/static/live.js", contentType: jsType, content: liveJS},
	{name: "SearchJS", path: "/static/search.js", contentType: jsType, content: searchJS},
}

// assetURLs maps each asset's name to a URL carrying a hash of its content,
// so browsers may cache it forever.
var assetURLs = func() map[string]string {
	urls := map[string]string{}
	for _, f := range assets {
		urls[f.name] = versioned(f.path, f.content)
	}
	return urls
}()

// assetRoutes serve every asset.
func assetRoutes() []route {
	var table []route
	for _, f := range assets {
		table = append(table, pageRoute(http.MethodGet, f.path, anyone, serveAsset(f.content, f.contentType)))
	}
	return table
}

// The pages. A page in the app shell has navigation and the viewer's menu; a
// bare page has neither.
var (
	signInTemplate    = barePage("sign-in.html")
	errorTemplate     = barePage("error.html")
	homeTemplate      = shellPage("home.html")
	settingsTemplate  = shellPage("settings.html")
	alertsTemplate    = shellPage("alerts.html")
	forbiddenTemplate = shellPage("forbidden.html")
	tokensTemplate    = shellPage("tokens.html")
	apiDocsTemplate   = shellPage("api-docs.html")
	notFoundTemplate  = shellPage("not-found.html")
	usersTemplate     = shellPage("users.html")
	newUserTemplate   = shellPage("user-new.html")
	userTemplate      = shellPage("user.html")
	groupsTemplate    = shellPage("groups.html")
	newGroupTemplate  = shellPage("group-new.html")
	groupTemplate     = shellPage("group.html")

	schedulesTemplate        = shellPage("schedules.html")
	newScheduleTemplate      = shellPage("schedule-new.html")
	scheduleTemplate         = shellPage("schedule.html")
	scheduleCalendarTemplate = shellPage("schedule-calendar.html")

	doorsTemplate   = shellPage("doors.html")
	newDoorTemplate = shellPage("door-new.html")
	doorTemplate    = shellPage("door.html")
	zonesTemplate   = shellPage("zones.html")
	newZoneTemplate = shellPage("zone-new.html")
	zoneTemplate    = shellPage("zone.html")
	meshTemplate    = shellPage("mesh.html")

	ruleTemplate           = shellPage("rule.html")
	overrideTemplate       = shellPage("override.html")
	doorCalendarTemplate   = shellPage("door-calendar.html")
	accessCalendarTemplate = shellPage("access-calendar.html")

	eventsTemplate = shellPage("events.html")

	enrollmentsTemplate = shellPage("enrollments.html")
	approvalTemplate    = shellPage("approval.html")

	codeTemplate       = shellPage("me-code.html")
	passwordTemplate   = shellPage("me-password.html")
	accessTemplate     = shellPage("me-access.html")
	doorAccessTemplate = shellPage("me-door.html")
	entriesTemplate    = shellPage("me-entries.html")
	requestsTemplate   = shellPage("me-requests.html")
	requestTemplate    = shellPage("me-request.html")

	adminRequestsTemplate = shellPage("requests.html")
	adminRequestTemplate  = shellPage("request.html")
	importTemplate        = shellPage("import.html")
	importedTemplate      = shellPage("imported.html")
)

// livePages are the pages with regions that follow the live stream for
// whoever views them and may watch it; the rest follow it only for the
// navigation's count of access requests.
var livePages = map[*template.Template]bool{
	doorsTemplate: true, doorTemplate: true, meshTemplate: true, enrollmentsTemplate: true, firmwareTemplate: true, dashboardTemplate: true,
}

// watchesLive may watch the live stream: whoever may see one of livePages
// (those who open doors, and those who manage firmware, whose page follows
// the rollout), and those who answer access requests, whose navigation
// counts the requests waiting.
var watchesLive = eitherOf(seesDoors, answersRequests)

// navItem is one link in the main navigation. A Reload link loads its page
// in full rather than through htmx, for a page whose scripts must run in
// order.
type navItem struct {
	Href    string
	Label   string
	Current bool
	Reload  bool
}

// markView is the site's mark as a page draws it: the logo served at Logo
// in the classes Fit, or the keypad mark in the classes Class when Logo is
// empty.
type markView struct {
	Logo  string
	Class string
	Fit   string
}

var templateFuncs = template.FuncMap{
	"navlink": func(href, label, path string) navItem {
		return navItem{Href: href, Label: label, Current: within(path, href)}
	},
	"reloadlink": func(href, label, path string) navItem {
		return navItem{Href: href, Label: label, Current: within(path, href), Reload: true}
	},
	"field": func(name, label, kind, value string, errors map[string]string, help string) fieldView {
		return fieldView{Name: name, Label: label, Type: kind, Value: value, Error: errors[name], Help: help}
	},
	"mark": func(logo, class, fit string) markView {
		return markView{Logo: logo, Class: class, Fit: fit}
	},
	"has":      slices.Contains[[]string],
	"describe": func(role string) string { return auth.RoleDescriptions[role] },
	"weekdays": func() []dayChoice { return dayChoices },
	"info":     info,
	"tip":      tip,
	"link": func(href, label string) navItem {
		return navItem{Href: href, Label: label}
	},
	"choicelist": func(name, legend string, choices []choice, problem, empty string) choiceList {
		return choiceList{Name: name, Legend: legend, Choices: choices, Error: problem, Empty: empty}
	},
	"described": func(v comboboxView, id string) comboboxView {
		v.Described = id
		return v
	},
	"picker": func(l choiceList, chosen string) choiceList {
		l.Picker = chosen
		return l
	},
	"combobox": func(id, name, none string, options []selectOption, problem, class string) comboboxView {
		v := comboboxView{ID: id, Name: name, None: none, NoneSelected: true, Options: options, Error: problem, Class: class}
		for _, o := range options {
			v.NoneSelected = v.NoneSelected && !o.Selected
		}
		return v
	},
	"settingcell": func(row settingRow, accent string) settingCell {
		return settingCell{settingRow: row, Accent: accent}
	},
	"numberrange": func(id string, in settings.Input) numberRange {
		return numberRange{ID: id, Input: in}
	},
	"certificates": func(id string, certificates []heldCertificate) certificateList {
		return certificateList{ID: id, Certificates: certificates}
	},
	"pagelinks": func(previous, next, back, forward, inset string) pageLinks {
		return pageLinks{Previous: previous, Next: next, Back: back, Forward: forward, Inset: inset}
	},
	"imageupload": func(name, noun, shown string, errors map[string]string, hint string) imageUpload {
		return imageUpload{Name: name, Noun: noun, Shown: shown, Error: errors[name], Hint: hint}
	},
	"deletion": func(title, about, action, confirm, blocked, class string) deletionView {
		return deletionView{Title: title, About: about, Action: action, Confirm: confirm, Blocked: blocked, Class: class}
	},
	"list": func(items ...string) []string { return items },
	"date": func(zone *time.Location, t time.Time) string { return shownAt(zone, t, longDateLayout) },
	"calendarkey": func(whose string, kinds ...string) calendarKey {
		return calendarKey{Whose: whose, Kinds: kinds}
	},
	"thumb": func(row doorRow, size string) thumbnailView {
		return thumbnailView{Row: row, Size: size}
	},
	"eventcells": func(row eventRow, cols string) eventCells {
		return eventCells{Row: row, Cols: cols}
	},
	"portalcard": func(href, title, about string) portalCard {
		return portalCard{Href: href, Title: title, About: about}
	},
	"spantable": func(label string, rows []spanRow) spanTable {
		return spanTable{Label: label, Rows: rows}
	},
	"bartable": func(label, name, unit, class string, rows []barRow, empty string) barTable {
		return barTable{Label: label, Name: name, Unit: unit, Class: class, Rows: rows, Empty: empty}
	},
}

// pageLinks are the links to the pages of a list before and after this
// one, Previous and Next (empty when there is none), labelled Back and
// Forward, inset from the edge of the list by the class Inset.
type pageLinks struct {
	Previous, Next string
	Back, Forward  string
	Inset          string
}

// imageUpload is a settings card's form for uploading a site picture:
// Name is the picture's, which the form posts to and names its file input
// after; Noun is what the label calls it; Shown is where the picture the
// site has is served, empty when it has none; Error is the problem with a
// refused upload, shown in place of Hint.
type imageUpload struct {
	Name, Noun string
	Shown      string
	Error      string
	Hint       string
}

// deletionView is a page's section for deleting what it shows: Title on
// its heading and button, About what deleting does, the form's Action,
// what Confirm asks, and Blocked, when not empty, why it cannot be
// deleted, shown in place of the button; Class adds classes, such as a
// width.
type deletionView struct {
	Title, About    string
	Action, Confirm string
	Blocked         string
	Class           string
}

// calendarKey is a calendar's key: what each of Kinds of interval means,
// with the code whose times it shows called Whose ("Your" or "Their").
type calendarKey struct {
	Whose string
	Kinds []string
}

// spanTable is a door's timeline as a table labelled Label.
type spanTable struct {
	Label string
	Rows  []spanRow
}

// portalCard is a card on the portal's home leading to one of its pages.
type portalCard struct {
	Href  string
	Title string
	About string
}

// eventCells is one event's row of cells, naming its door, its user, or
// both, as Cols says.
type eventCells struct {
	Row  eventRow
	Cols string
}

// pager is where a page of a list sits in the whole list: Total items in
// all, From and To the numbers, from 1, of the first and last on this page,
// and links to the pages before and after it, empty when there is none.
type pager struct {
	Total    int
	From, To int
	Previous string
	Next     string
}

// pagerOf is the pager of page, holding perPage items of which shown are on
// it, of total items, linking to other pages with link.
func pagerOf(page, perPage, shown, total int, link func(page int) string) pager {
	first := (page - 1) * perPage
	p := pager{Total: total, From: first + 1, To: first + shown}
	if page > 1 {
		p.Previous = link(page - 1)
	}
	if p.To < total {
		p.Next = link(page + 1)
	}
	return p
}

// choiceList is a list of checkboxes sharing the form field Name, with
// what is wrong with them and what to say when there is nothing to choose.
type choiceList struct {
	Name    string
	Legend  string
	Choices []choice
	Error   string
	Empty   string
	// Picker is the id of the list showing the choices checked, when the
	// search script makes the list a picker that adds and removes them
	// rather than narrowing the list.
	Picker string
}

// selectOption is one option of a select.
type selectOption struct {
	Value    string
	Label    string
	Selected bool
}

// idOption is the option of a select choosing what has id, labelled
// label.
func idOption(id int64, label string, selected bool) selectOption {
	return selectOption{Value: strconv.FormatInt(id, 10), Label: label, Selected: selected}
}

// labelled is name followed by detail in brackets, name alone without
// detail.
func labelled(name, detail string) string {
	if detail == "" {
		return name
	}
	return name + " (" + detail + ")"
}

// comboboxView is a select of Options with the id ID and the field name
// Name, first offering None, when set, which is selected when no option
// is, with what is wrong with the choice and the classes Class beside
// the input's own, and the id of the element that describes it, if any,
// in Described.
type comboboxView struct {
	ID           string
	Name         string
	None         string
	NoneSelected bool
	Options      []selectOption
	Error        string
	Class        string
	Described    string
}

// DescribedBy is the ids of the elements that describe the select,
// space separated: Described, then its error's when it has one.
func (v comboboxView) DescribedBy() string {
	var ids []string
	if v.Described != "" {
		ids = append(ids, v.Described)
	}
	if v.Error != "" {
		ids = append(ids, v.ID+"-error")
	}
	return strings.Join(ids, " ")
}

// thumbnailView is a door's primary picture as a thumbnail of Size, given
// as classes.
type thumbnailView struct {
	Row  doorRow
	Size string
}

// within reports whether path is the page href or, for any page but a
// home (the portal's and the administration's), one below it.
func within(path, href string) bool {
	return path == href || (href != "/" && href != dashboardPath && strings.HasPrefix(path, href+"/"))
}

// fieldView is one labelled input of a form, with its problem or, without
// one, its help.
type fieldView struct {
	Name  string
	Label string
	Type  string
	Value string
	Error string
	Help  string
}

func barePage(name string) *template.Template {
	return parsePage("ui/templates/base.html", "ui/templates/"+name)
}

func shellPage(name string) *template.Template {
	return parsePage("ui/templates/base.html", "ui/templates/shell.html", "ui/templates/parts.html", "ui/templates/"+name)
}

func parsePage(files ...string) *template.Template {
	return template.Must(template.New("").Funcs(templateFuncs).ParseFS(templateFiles, files...))
}

// versioned is path with a query naming a hash of content.
func versioned(path string, content []byte) string {
	sum := sha256.Sum256(content)
	return path + "?v=" + hex.EncodeToString(sum[:6])
}

// pageData is what every page template receives.
type pageData struct {
	Title  string
	Site   string
	Assets map[string]string
	// Path is the requested path, for marking the current navigation link,
	// and URI the path with its query, for reloading part of the page.
	Path string
	URI  string
	// Viewer is the signed-in person, nil on a page for signed-out people.
	Viewer  *auth.User
	IsAdmin bool
	// Portal is true on the portal's pages, which every signed-in person
	// uses, and false in the administration. Passwords is true when the
	// portal offers the viewer choosing a password, and AdminEntry is the first part
	// of the administration the viewer may use, empty when none.
	Portal     bool
	Passwords  bool
	AdminEntry string
	// Counted is true when the navigation shows Waiting, how many access
	// requests wait for an answer, to a viewer who manages users. Live is
	// true when the page follows the live stream.
	Counted bool
	Waiting int
	Live    bool
	Flash   string
	// Logo is where the site's logo is served, empty when it has none and
	// the page shows the keypad mark.
	Logo string
	// Theme is the colors the page is drawn in, and Zone the site
	// timezone every time it shows is read in; both are zero on a page
	// drawn without the settings.
	Theme settings.Theme
	Zone  *time.Location
	// Content is the page's own data.
	Content any
}

// render writes page with status. It takes the flash message, if any, off
// the request so it shows once.
func (a *App) render(w http.ResponseWriter, r *http.Request, status int, page *template.Template, title string, viewer *auth.User, content any) {
	current, err := a.settings.Current(r.Context())
	if err != nil {
		a.pageError(w, r, err)
		return
	}
	logo, err := a.imageURL(r, logoImage)
	if err != nil {
		a.pageError(w, r, err)
		return
	}
	data := pageData{
		Title:     title + " · " + current.SiteName,
		Site:      current.SiteName,
		Assets:    assetURLs,
		Path:      r.URL.Path,
		URI:       r.URL.RequestURI(),
		Viewer:    viewer,
		IsAdmin:   viewer != nil && viewer.Has(auth.RoleAdmin),
		Portal:    inPortal(r.URL.Path),
		Passwords: viewer != nil && !viewer.PasswordFormsHidden(current.OIDC),
		Flash:     a.takeFlash(w, r),
		Logo:      logo,
		Theme:     current.Theme,
		Zone:      current.Zone,
		Content:   content,
	}
	if viewer != nil {
		data.AdminEntry = adminEntry(*viewer)
		data.Counted = !data.Portal && holds(*viewer, answersRequests)
	}
	if data.Counted {
		data.Waiting, err = a.requests.Waiting(r.Context())
		if err != nil {
			a.pageError(w, r, err)
			return
		}
	}
	data.Live = livePages[page] && holds(*viewer, watchesLive) || data.Counted
	writePage(w, status, page, data)
}

// pageError logs err under a fresh request id and shows a page naming only
// the id. It reads no settings, since they may be what failed.
func (a *App) pageError(w http.ResponseWriter, r *http.Request, err error) {
	id := a.logFailure(r, err)
	writePage(w, http.StatusInternalServerError, errorTemplate, pageData{
		Title:   "Something went wrong",
		Assets:  assetURLs,
		Content: id,
	})
}

// logFailure logs err under a fresh request id, naming the client that
// made r, and returns the id.
func (a *App) logFailure(r *http.Request, err error) string {
	id := hex.EncodeToString(a.entropy.Bytes(requestIDBytes))
	a.log.Error("request failed",
		connector.Field{Key: "request_id", Value: id},
		connector.Field{Key: "error", Value: err.Error()},
		connector.Field{Key: "client", Value: a.client(r)})
	return id
}

// writePage executes page fully before writing, so a template failure cannot
// leave half a page behind a success status. The templates are fixed and
// every one is rendered by the entrypoint suite, so execution does not fail.
func writePage(w http.ResponseWriter, status int, page *template.Template, data pageData) {
	var out bytes.Buffer
	_ = page.ExecuteTemplate(&out, "base", data)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = out.WriteTo(w)
}

func serveAsset(content []byte, contentType string) viewerHandler {
	return func(w http.ResponseWriter, _ *http.Request, _ auth.User) {
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		_, _ = w.Write(content)
	}
}

// faviconTemplate draws the favicon, the keypad mark every page's head
// links to.
var faviconTemplate = parsePage("ui/templates/base.html")

// faviconImages is what the favicon is, in order of preference: the
// uploaded favicon, then the logo.
var faviconImages = []siteImage{faviconImage, logoImage}

// favicon serves the uploaded favicon, or the logo when the site has no
// favicon, or the keypad mark in the theme's accent colors when it has
// neither.
func (a *App) favicon(w http.ResponseWriter, r *http.Request, _ auth.User) {
	current, err := a.settings.Current(r.Context())
	if err != nil {
		a.pageError(w, r, err)
		return
	}
	for _, img := range faviconImages {
		stored, found, err := a.settings.Image(r.Context(), img.kind)
		if err != nil {
			a.pageError(w, r, err)
			return
		}
		if found {
			writeImage(w, faviconImage, stored.Data)
			return
		}
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	_ = faviconTemplate.ExecuteTemplate(w, "favicon", current.Theme)
}

// apiDocsPath is the API documentation page, a page of the portal.
const apiDocsPath = "/api-docs"

func (a *App) apiDocsPage(w http.ResponseWriter, r *http.Request, viewer auth.User) {
	a.render(w, r, http.StatusOK, apiDocsTemplate, "API documentation", &viewer, apiPrefix+"/openapi.json")
}
