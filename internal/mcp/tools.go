package mcp

import (
	"context"
	"encoding/base64"
	"strings"

	"github.com/drkgrntt/appkit/usage"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"job-tracker/internal/apperr"
	"job-tracker/internal/applications"
	"job-tracker/internal/dates"
	"job-tracker/internal/documents"
	"job-tracker/internal/searches"
	"job-tracker/internal/uploadlinks"
	"job-tracker/internal/wins"
)

// Inputs for updates: a field left out is unchanged, and "" clears an optional one.

type applicationSearch struct {
	Query       string `json:"query,omitempty" jsonschema:"part of the company, role, notes or listing text; blank lists everything"`
	Status      string `json:"status,omitempty" jsonschema:"saved, applied, screening, interviewing, offer, rejected or withdrawn; blank for all"`
	AppliedFrom string `json:"applied_from,omitempty" jsonschema:"only applications applied for on or after this date"`
	AppliedTo   string `json:"applied_to,omitempty" jsonschema:"only applications applied for on or before this date"`
	Priority    string `json:"priority,omitempty" jsonschema:"hot, warm or cold; blank for all"`
	Search      string `json:"search,omitempty" jsonschema:"blank for the active search, all for every search, or a search id from list_searches"`
	FollowUpBy  string `json:"follow_up_by,omitempty" jsonschema:"only open applications with a follow-up date on or before this date, soonest first"`
}

type idInput struct {
	ID string `json:"id" jsonschema:"the record's id"`
}

type documentSearch struct {
	Query string `json:"query,omitempty" jsonschema:"part of a title (the question) or the text; blank lists everything"`
	Kind  string `json:"kind,omitempty" jsonschema:"cover_letter or answer; blank for both"`
}

type winSearch struct {
	Query     string `json:"query,omitempty" jsonschema:"part of the title, story or employer"`
	Skill     string `json:"skill,omitempty" jsonschema:"one skill tag, exactly"`
	PastJobID string `json:"past_job_id,omitempty"`
}

type querySearch struct {
	Query string `json:"query,omitempty" jsonschema:"part of the employer, title, pros, cons or notes"`
}

type applicationInput struct {
	ID           string  `json:"id,omitempty" jsonschema:"leave out to create; required to update"`
	Company      *string `json:"company,omitempty" jsonschema:"required to create"`
	Role         *string `json:"role,omitempty" jsonschema:"required to create"`
	ListingURL   *string `json:"listing_url,omitempty"`
	ListingText  *string `json:"listing_text,omitempty" jsonschema:"the full listing as it is now. It can be filled in once and never changed, so paste the whole thing"`
	Status       string  `json:"status,omitempty" jsonschema:"when creating only; default saved. Use set_application_status afterwards"`
	AppliedOn    *string `json:"applied_on,omitempty"`
	PayNote      *string `json:"pay_note,omitempty"`
	Notes        *string `json:"notes,omitempty"`
	ResumeDocURL *string `json:"resume_doc_url,omitempty" jsonschema:"link to the tailored resume Google Doc"`
	FollowUpOn   *string `json:"follow_up_on,omitempty" jsonschema:"date to follow up; blank clears it"`
	Contact      *string `json:"contact,omitempty" jsonschema:"who to follow up with"`
	Priority     *string `json:"priority,omitempty" jsonschema:"hot, warm or cold; blank clears it"`
}

type uploadURLInput struct {
	ApplicationID string `json:"application_id"`
}

type applicationUpdate struct {
	ID         string  `json:"id"`
	Notes      *string `json:"notes,omitempty" jsonschema:"text for the notes; see notes_mode"`
	NotesMode  string  `json:"notes_mode,omitempty" jsonschema:"append (the default) adds notes after the existing ones; replace swaps them"`
	PayNote    *string `json:"pay_note,omitempty" jsonschema:"blank clears it"`
	Priority   *string `json:"priority,omitempty" jsonschema:"hot, warm or cold; blank clears it"`
	FollowUpOn *string `json:"follow_up_on,omitempty" jsonschema:"date to follow up, such as 2027-01-05; blank clears it"`
}

type statusInput struct {
	ID     string `json:"id"`
	Status string `json:"status" jsonschema:"saved, applied, screening, interviewing, offer, rejected or withdrawn"`
	Note   string `json:"note,omitempty" jsonschema:"why, or what happened"`
}

type documentInput struct {
	ID            string  `json:"id,omitempty" jsonschema:"leave out to create; required to update"`
	ApplicationID string  `json:"application_id,omitempty" jsonschema:"required to create"`
	Kind          *string `json:"kind,omitempty" jsonschema:"cover_letter or answer; required to create"`
	Title         *string `json:"title,omitempty" jsonschema:"for an answer, the question"`
	Body          *string `json:"body,omitempty" jsonschema:"markdown, kept exactly as written"`
}

type pdfInput struct {
	ApplicationID string `json:"application_id"`
	Filename      string `json:"filename"`
	ContentBase64 string `json:"content_base64" jsonschema:"the PDF, base64 encoded. Over about 700 KB won't fit; upload those in the web app"`
}

type pastJobInput struct {
	ID        string  `json:"id,omitempty" jsonschema:"leave out to create; required to update"`
	Employer  *string `json:"employer,omitempty" jsonschema:"required to create"`
	Title     *string `json:"title,omitempty"`
	StartedOn *string `json:"started_on,omitempty"`
	EndedOn   *string `json:"ended_on,omitempty"`
	Pros      *string `json:"pros,omitempty"`
	Cons      *string `json:"cons,omitempty"`
	Notes     *string `json:"notes,omitempty"`
}

type winInput struct {
	ID        string    `json:"id,omitempty" jsonschema:"leave out to create; required to update"`
	PastJobID *string   `json:"past_job_id,omitempty"`
	Title     *string   `json:"title,omitempty" jsonschema:"required to create"`
	Story     *string   `json:"story,omitempty"`
	Skills    *[]string `json:"skills,omitempty" jsonschema:"replaces the tags; lower-cased and de-duplicated"`
}

func pick(dst *string, src *string) {
	if src != nil {
		*dst = *src
	}
}

func (t tools) today() dates.Date { return dates.Today(t.Now(), t.Location) }

func (t tools) searchApplications(ctx context.Context, in applicationSearch) (any, error) {
	from, err := day("applied_from", in.AppliedFrom, dates.Date{})
	if err != nil {
		return nil, err
	}
	to, err := day("applied_to", in.AppliedTo, dates.Date{})
	if err != nil {
		return nil, err
	}
	by, err := day("follow_up_by", in.FollowUpBy, dates.Date{})
	if err != nil {
		return nil, err
	}
	f := applications.Filter{Query: in.Query, Status: in.Status, From: from, To: to, Priority: in.Priority, FollowUpBy: by}
	switch s := strings.TrimSpace(in.Search); s {
	case "":
	case "all":
		f.AllSearches = true
	default:
		sid, err := requiredID("search", s)
		if err != nil {
			return nil, err
		}
		f.SearchID = sid
	}
	if !by.IsZero() {
		f.Sort = "follow_up"
	}
	found, more, err := applications.List(ctx, t.DB, f)
	if err != nil {
		return nil, err
	}
	return limit(found, more), nil
}

func (t tools) getApplication(ctx context.Context, in idInput) (any, error) {
	appID, err := requiredID("id", in.ID)
	if err != nil {
		return nil, err
	}
	a, err := applications.Get(ctx, t.DB, appID)
	if err != nil {
		return nil, err
	}
	events, err := applications.Events(ctx, t.DB, appID)
	if err != nil {
		return nil, err
	}
	docs, err := documents.ForApplication(ctx, t.DB, appID)
	if err != nil {
		return nil, err
	}
	pdfs, err := documents.PDFs(ctx, t.DB, appID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"application": a, "history": events, "documents": docs, "resume_pdfs": pdfs}, nil
}

func (t tools) searchDocuments(ctx context.Context, in documentSearch) (any, error) {
	found, more, err := documents.Search(ctx, t.DB, in.Query, in.Kind)
	if err != nil {
		return nil, err
	}
	return limit(found, more), nil
}

func (t tools) searchWins(ctx context.Context, in winSearch) (any, error) {
	job, err := id("past_job_id", in.PastJobID)
	if err != nil {
		return nil, err
	}
	found, more, err := wins.Search(ctx, t.DB, wins.Filter{Query: in.Query, Skill: in.Skill, JobID: job})
	if err != nil {
		return nil, err
	}
	return limit(found, more), nil
}

func (t tools) listPastJobs(ctx context.Context, in querySearch) (any, error) {
	found, more, err := wins.Jobs(ctx, t.DB, in.Query)
	if err != nil {
		return nil, err
	}
	return limit(found, more), nil
}

type noInput struct{}

func (t tools) listSkills(ctx context.Context, _ noInput) (any, error) {
	counts, err := wins.SkillCounts(ctx, t.DB)
	if counts == nil {
		counts = []wins.SkillCount{}
	}
	return map[string]any{"skills": counts}, err
}

func (t tools) listSearches(ctx context.Context, _ noInput) (any, error) {
	list, err := searches.List(ctx, t.DB)
	if list == nil {
		list = []searches.Search{}
	}
	return map[string]any{"searches": list}, err
}

type searchStart struct {
	Name string `json:"name" jsonschema:"what to call the new search, such as Spring 2030"`
}

func (t tools) startSearch(ctx context.Context, in searchStart) (any, error) {
	created, err := searches.Start(ctx, t.DB, in.Name)
	return recordRef{created.String()}, err
}

type usageInput struct {
	Days  int  `json:"days,omitempty"`
	ByDay bool `json:"by_day,omitempty"`
}

func (t tools) addReadTools(s *sdk.Server) {
	add(s, "usage_report", "How often each signed-in page (by route pattern) and tool was used over the last days (default 30, at most 365; by_day splits them by UTC day). Your own.", true,
		func(ctx context.Context, in usageInput) (any, error) { return usage.Read(ctx, in.Days, in.ByDay) })
	add(s, "list_searches", "The user's job searches (rounds of applying), the active one first, with how many applications each holds.", true, t.listSearches)
	add(s, "search_applications", "Find applications in the active search (or all searches, or one by id) by text, status, priority, applied date or follow-up date, most recently changed first. Listing text is left out: use get_application.", true, t.searchApplications)
	add(s, "get_application", "One application in full: the listing snapshot, status history, cover letters and answers, and the resume PDF versions (without file contents).", true, t.getApplication)
	add(s, "search_documents", "Find cover letters and answers across every application, to reuse past wording.", true, t.searchDocuments)
	add(s, "search_wins", "Find wins (achievements worth reusing) by text, skill tag or past job.", true, t.searchWins)
	add(s, "list_past_jobs", "Past jobs with their pros and cons, most recent first.", true, t.listPastJobs)
	add(s, "list_skills", "Every skill tag used on a win, with how many wins use it.", true, t.listSkills)
}

func (t tools) saveApplication(ctx context.Context, in applicationInput) (any, error) {
	var in2 applications.Input
	appID, err := id("id", in.ID)
	if err != nil {
		return nil, err
	}
	if appID.Valid {
		if in.Status != "" {
			return nil, apperr.Invalid("Use set_application_status to change the status.")
		}
		cur, err := applications.Get(ctx, t.DB, appID.UUID)
		if err != nil {
			return nil, err
		}
		in2 = applications.Input{Company: cur.Company, Role: cur.Role, ListingURL: cur.ListingURL, ListingText: cur.ListingText,
			AppliedOn: cur.AppliedOn, PayNote: cur.PayNote, Notes: cur.Notes, ResumeDocURL: cur.ResumeDocURL,
			FollowUpOn: cur.FollowUpOn, Contact: cur.Contact, Priority: cur.Priority}
	}
	pick(&in2.Company, in.Company)
	pick(&in2.Role, in.Role)
	pick(&in2.ListingURL, in.ListingURL)
	pick(&in2.ListingText, in.ListingText)
	pick(&in2.PayNote, in.PayNote)
	pick(&in2.Notes, in.Notes)
	pick(&in2.ResumeDocURL, in.ResumeDocURL)
	pick(&in2.Contact, in.Contact)
	pick(&in2.Priority, in.Priority)
	if in.FollowUpOn != nil {
		if in2.FollowUpOn, err = day("follow_up_on", *in.FollowUpOn, dates.Date{}); err != nil {
			return nil, err
		}
	}

	if in.AppliedOn != nil {
		if in2.AppliedOn, err = day("applied_on", *in.AppliedOn, dates.Date{}); err != nil {
			return nil, err
		}
	}
	if !appID.Valid {
		created, err := applications.Create(ctx, t.DB, in2, in.Status, t.today())
		return recordRef{created.String()}, err
	}
	return recordRef{appID.UUID.String()}, applications.Update(ctx, t.DB, appID.UUID, in2)
}

func (t tools) updateApplication(ctx context.Context, in applicationUpdate) (any, error) {
	appID, err := requiredID("id", in.ID)
	if err != nil {
		return nil, err
	}
	c := applications.Change{Notes: in.Notes, PayNote: in.PayNote, Priority: in.Priority}
	switch strings.TrimSpace(in.NotesMode) {
	case "", "append":
		c.AppendNotes = true
	case "replace":
	default:
		return nil, apperr.Invalid("notes_mode must be append or replace.")
	}
	if in.FollowUpOn != nil {
		d, err := day("follow_up_on", *in.FollowUpOn, dates.Date{})
		if err != nil {
			return nil, err
		}
		c.FollowUpOn = &d
	}
	return recordRef{appID.String()}, applications.Patch(ctx, t.DB, appID, c)
}

func (t tools) setApplicationStatus(ctx context.Context, in statusInput) (any, error) {
	appID, err := requiredID("id", in.ID)
	if err != nil {
		return nil, err
	}
	return recordRef{appID.String()}, applications.SetStatus(ctx, t.DB, appID, in.Status, in.Note, t.today())
}

func (t tools) saveDocument(ctx context.Context, in documentInput) (any, error) {
	var in2 documents.Input
	docID, err := id("id", in.ID)
	if err != nil {
		return nil, err
	}
	var appID = in.ApplicationID
	if docID.Valid {
		cur, err := documents.Get(ctx, t.DB, docID.UUID)
		if err != nil {
			return nil, err
		}
		in2 = documents.Input{Kind: cur.Kind, Title: cur.Title, Body: cur.Body}
	}
	pick(&in2.Kind, in.Kind)
	pick(&in2.Title, in.Title)
	pick(&in2.Body, in.Body)
	if docID.Valid {
		return recordRef{docID.UUID.String()}, documents.Update(ctx, t.DB, docID.UUID, in2)
	}
	owner, err := requiredID("application_id", appID)
	if err != nil {
		return nil, err
	}
	created, err := documents.Add(ctx, t.DB, owner, in2)
	return recordRef{created.String()}, err
}

func (t tools) attachResumePDF(ctx context.Context, in pdfInput) (any, error) {
	appID, err := requiredID("application_id", in.ApplicationID)
	if err != nil {
		return nil, err
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(in.ContentBase64))
	if err != nil {
		return nil, apperr.Invalid("content_base64 is not valid base64.")
	}
	return documents.AddPDF(ctx, t.DB, appID, in.Filename, data)
}

func (t tools) getResumeUploadURL(ctx context.Context, in uploadURLInput) (any, error) {
	appID, err := requiredID("application_id", in.ApplicationID)
	if err != nil {
		return nil, err
	}
	secret, expires, err := uploadlinks.Create(ctx, t.DB, appID, t.Now())
	if err != nil {
		return nil, err
	}
	url := strings.TrimRight(t.BaseURL, "/") + "/upload/" + secret
	return map[string]any{
		"url":        url,
		"expires_at": expires,
		"curl":       "curl --fail-with-body -X PUT --data-binary @resume.pdf '" + url + "?filename=resume.pdf'",
		"note":       "Works once, for this application only, until it expires. Replace resume.pdf with the file's path. The PDF is saved as the next version.",
	}, nil
}

func (t tools) savePastJob(ctx context.Context, in pastJobInput) (any, error) {
	var in2 wins.PastJobInput
	jobID, err := id("id", in.ID)
	if err != nil {
		return nil, err
	}
	if jobID.Valid {
		cur, err := wins.GetJob(ctx, t.DB, jobID.UUID)
		if err != nil {
			return nil, err
		}
		in2 = wins.PastJobInput{Employer: cur.Employer, Title: cur.Title, StartedOn: cur.StartedOn, EndedOn: cur.EndedOn,
			Pros: cur.Pros, Cons: cur.Cons, Notes: cur.Notes}
	}
	pick(&in2.Employer, in.Employer)
	pick(&in2.Title, in.Title)
	pick(&in2.Pros, in.Pros)
	pick(&in2.Cons, in.Cons)
	pick(&in2.Notes, in.Notes)
	if in.StartedOn != nil {
		if in2.StartedOn, err = day("started_on", *in.StartedOn, dates.Date{}); err != nil {
			return nil, err
		}
	}
	if in.EndedOn != nil {
		if in2.EndedOn, err = day("ended_on", *in.EndedOn, dates.Date{}); err != nil {
			return nil, err
		}
	}
	if jobID.Valid {
		return recordRef{jobID.UUID.String()}, wins.UpdateJob(ctx, t.DB, jobID.UUID, in2)
	}
	created, err := wins.CreateJob(ctx, t.DB, in2)
	return recordRef{created.String()}, err
}

func (t tools) saveWin(ctx context.Context, in winInput) (any, error) {
	var in2 wins.WinInput
	winID, err := id("id", in.ID)
	if err != nil {
		return nil, err
	}
	if winID.Valid {
		cur, err := wins.GetWin(ctx, t.DB, winID.UUID)
		if err != nil {
			return nil, err
		}
		in2 = wins.WinInput{PastJobID: cur.PastJobID, Title: cur.Title, Story: cur.Story, Skills: cur.Skills}
	}
	pick(&in2.Title, in.Title)
	pick(&in2.Story, in.Story)
	if in.PastJobID != nil {
		if in2.PastJobID, err = id("past_job_id", *in.PastJobID); err != nil {
			return nil, err
		}
	}
	if in.Skills != nil {
		in2.Skills = *in.Skills
	}
	if winID.Valid {
		return recordRef{winID.UUID.String()}, wins.UpdateWin(ctx, t.DB, winID.UUID, in2)
	}
	created, err := wins.CreateWin(ctx, t.DB, in2)
	return recordRef{created.String()}, err
}

type recordRef struct {
	ID string `json:"id"`
}

func (t tools) addWriteTools(s *sdk.Server) {
	add(s, "start_search", "Start a new job search. This closes the active one, which stays readable. Only when the user asks for a fresh round; new applications go into the new search.", false, t.startSearch)

	add(s, "save_application", "Create an application (company and role required), or update one by id. Paste the full listing text when creating: it is saved as a snapshot that can't change later.", false, t.saveApplication)
	add(s, "update_application", "Change an application's notes, pay note, priority or follow-up date without resending the rest. Notes are added after the existing ones unless notes_mode is replace. Each change is recorded in the history. Use set_application_status for the status.", false, t.updateApplication)
	add(s, "set_application_status", "Move an application to a new status and record it in its history. Moving to applied sets the applied date if there is none.", false, t.setApplicationStatus)
	add(s, "save_document", "Create or update a cover letter or an answer (markdown) on an application. For an answer, the title is the question.", false, t.saveDocument)
	add(s, "attach_resume_pdf", "Save the resume PDF as sent, as the next version of that application. Saved versions never change.", false, t.attachResumePDF)
	add(s, "get_resume_upload_url", "Get a short-lived, single-use link for uploading a resume PDF to an application with curl from the user's own machine, so the file never passes through this conversation. Use it instead of attach_resume_pdf for anything large. The upload saves as the next version.", false, t.getResumeUploadURL)
	add(s, "save_past_job", "Create or update a past job: employer, dates, pros and cons.", false, t.savePastJob)
	add(s, "save_win", "Create or update a win: an achievement worth reusing, with skill tags and an optional past job.", false, t.saveWin)
}
