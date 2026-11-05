package web

import (
	"net/http"
	"time"

	"github.com/google/uuid"
	"quizlock.local/server/internal/license"
)

type licensePage struct {
	Ready   bool
	Input   license.IssueInput
	Preview *license.Preview
	Issued  *license.Issued
	Items   []license.Issued
}

func (w *Web) licenseRoutes(admin *http.ServeMux) {
	admin.Handle("GET /licenses", w.auth(http.HandlerFunc(w.licensesPage)))
	admin.Handle("POST /licenses/preview", w.auth(http.HandlerFunc(w.previewLicenseForm)))
	admin.Handle("POST /licenses", w.auth(http.HandlerFunc(w.issueLicenseForm)))
	admin.Handle("GET /api/admin/licenses", w.auth(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		items, err := w.Licenses.List(r.Context(), r.URL.Query().Get("machineId"), time.Now())
		w.apiResult(rw, items, err)
	})))
	admin.Handle("POST /api/admin/licenses/preview", w.auth(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		var input license.IssueInput
		if err := decodeJSON(r, &input); err != nil {
			w.apiResult(rw, nil, err)
			return
		}
		value, err := w.Licenses.Preview(r.Context(), input, time.Now())
		w.apiResult(rw, value, err)
	})))
	admin.Handle("POST /api/admin/licenses", w.auth(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		var input license.IssueInput
		if err := decodeJSON(r, &input); err != nil {
			w.apiResult(rw, nil, err)
			return
		}
		value, err := w.Licenses.Issue(r.Context(), input, time.Now())
		w.apiResult(rw, value, err)
	})))
}

func (w *Web) renderLicenses(rw http.ResponseWriter, r *http.Request, data licensePage, message string) {
	items, err := w.Licenses.List(r.Context(), r.URL.Query().Get("machineId"), time.Now())
	if err != nil {
		w.apiResult(rw, nil, err)
		return
	}
	data.Items, data.Ready = items, w.Licenses.Ready()
	if data.Input.OperationID == "" {
		data.Input.OperationID = uuid.NewString()
	}
	w.render(rw, r, "licenses", pageData{Title: "授权管理", Nav: "licenses", Error: message, Data: data})
}

func (w *Web) licensesPage(rw http.ResponseWriter, r *http.Request) {
	w.renderLicenses(rw, r, licensePage{Input: license.IssueInput{MachineID: r.URL.Query().Get("machineId")}}, "")
}

func licenseForm(r *http.Request) license.IssueInput {
	return license.IssueInput{OperationID: r.FormValue("operationId"), MachineID: r.FormValue("machineId"), Term: r.FormValue("term"), ExpectedLicenseID: r.FormValue("expectedLicenseId"), Remark: r.FormValue("remark")}
}

func (w *Web) previewLicenseForm(rw http.ResponseWriter, r *http.Request) {
	input := licenseForm(r)
	preview, err := w.Licenses.Preview(r.Context(), input, time.Now())
	data, message := licensePage{Input: input}, ""
	if err == nil {
		data.Preview = &preview
		data.Input.MachineID, data.Input.ExpectedLicenseID = preview.MachineID, preview.BaseLicenseID
	} else {
		message = err.Error()
	}
	w.renderLicenses(rw, r, data, message)
}

func (w *Web) issueLicenseForm(rw http.ResponseWriter, r *http.Request) {
	input := licenseForm(r)
	issued, err := w.Licenses.Issue(r.Context(), input, time.Now())
	data, message := licensePage{Input: input}, ""
	if err == nil {
		data.Issued = &issued
		data.Input.OperationID = uuid.NewString()
	} else {
		message = err.Error()
	}
	w.renderLicenses(rw, r, data, message)
}
