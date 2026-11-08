package web

import (
	"net/http"
	"time"

	"quizlock.local/server/internal/androidupdate"
	"quizlock.local/server/internal/clientupdate"
	"quizlock.local/server/internal/device"
)

func (w *Web) updateRepository() clientupdate.Repository {
	return clientupdate.Repository{Store: w.Store, PrivateKey: w.Licenses.PrivateKey}
}

func (w *Web) clientUpdateRoutes(public, admin *http.ServeMux) {
	w.androidUpdateRoutes(public, admin)
	admin.Handle("GET /client-updates", w.auth(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		items, err := w.updateRepository().List(r.Context())
		if err != nil {
			w.serverError(rw, err)
			return
		}
		androidItems, err := w.androidUpdateRepository().List(r.Context())
		if err != nil {
			w.serverError(rw, err)
			return
		}
		w.render(rw, r, "client-updates", pageData{Title: "客户端版本", Nav: "client-updates", Data: struct {
			Ready        bool
			Items        []clientupdate.Release
			AndroidItems []androidupdate.Release
		}{w.Licenses.Ready(), items, androidItems}})
	})))
	admin.Handle("POST /api/admin/client-updates", w.auth(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		controller := http.NewResponseController(rw)
		_ = controller.SetReadDeadline(time.Now().Add(15 * time.Minute))
		_ = controller.SetWriteDeadline(time.Now().Add(15 * time.Minute))
		err := r.ParseMultipartForm(1 << 20)
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
		if err != nil {
			http.Error(rw, "上传内容无效或超过512MiB", http.StatusBadRequest)
			return
		}
		file, _, err := r.FormFile("package")
		if err != nil {
			http.Error(rw, "请选择客户端ZIP安装包", http.StatusBadRequest)
			return
		}
		defer file.Close()
		value, err := w.updateRepository().Publish(r.Context(), r.FormValue("version"), r.FormValue("notes"), file)
		w.apiResult(rw, value, err)
	})))
	admin.Handle("POST /client-updates/{id}/withdraw", w.auth(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if err := w.updateRepository().Withdraw(r.Context(), r.PathValue("id")); err != nil {
			w.apiResult(rw, nil, err)
			return
		}
		http.Redirect(rw, r, "/client-updates", http.StatusSeeOther)
	})))
	public.Handle("GET /api/device/client-update", w.deviceAuth(func(rw http.ResponseWriter, r *http.Request, _ device.Device) {
		value, err := w.updateRepository().Current(r.Context())
		w.apiResult(rw, struct {
			Release *clientupdate.Manifest `json:"release"`
		}{value}, err)
	}))
	public.Handle("GET /api/device/client-update/{id}/package", w.deviceAuth(func(rw http.ResponseWriter, r *http.Request, _ device.Device) {
		file, m, err := w.updateRepository().OpenCurrent(r.Context(), r.PathValue("id"))
		if err != nil {
			http.NotFound(rw, r)
			return
		}
		defer file.Close()
		_ = http.NewResponseController(rw).SetWriteDeadline(time.Now().Add(15 * time.Minute))
		rw.Header().Set("Content-Type", "application/zip")
		rw.Header().Set("Content-Disposition", "attachment; filename=quizlock-windows-x64-"+m.Version+".zip")
		http.ServeContent(rw, r, "client.zip", m.PublishedAt, file)
	}))
}
