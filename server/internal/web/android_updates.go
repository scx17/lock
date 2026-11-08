package web

import (
	"net/http"
	"time"

	"quizlock.local/server/internal/androidupdate"
	"quizlock.local/server/internal/device"
)

func (w *Web) androidUpdateRepository() androidupdate.Repository {
	return androidupdate.Repository{Store: w.Store}
}

func (w *Web) androidUpdateRoutes(public, admin *http.ServeMux) {
	admin.Handle("POST /api/admin/android-updates", w.auth(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		controller := http.NewResponseController(rw)
		_ = controller.SetReadDeadline(time.Now().Add(15 * time.Minute))
		_ = controller.SetWriteDeadline(time.Now().Add(15 * time.Minute))
		err := r.ParseMultipartForm(1 << 20)
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
		if err != nil {
			http.Error(rw, "上传内容无效或超过128MiB", http.StatusBadRequest)
			return
		}
		file, _, err := r.FormFile("package")
		if err != nil {
			http.Error(rw, "请选择 Android APK 安装包", http.StatusBadRequest)
			return
		}
		defer file.Close()
		value, err := w.androidUpdateRepository().Publish(r.Context(), r.FormValue("notes"), file)
		w.apiResult(rw, value, err)
	})))
	admin.Handle("POST /android-updates/{id}/withdraw", w.auth(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if err := w.androidUpdateRepository().Withdraw(r.Context(), r.PathValue("id")); err != nil {
			w.apiResult(rw, nil, err)
			return
		}
		http.Redirect(rw, r, "/client-updates", http.StatusSeeOther)
	})))
	public.Handle("GET /api/device/android-update", w.deviceAuth(func(rw http.ResponseWriter, r *http.Request, _ device.Device) {
		value, err := w.androidUpdateRepository().Current(r.Context())
		w.apiResult(rw, struct {
			Release *androidupdate.Release `json:"release"`
		}{value}, err)
	}))
	public.Handle("GET /api/device/android-update/{id}/package", w.deviceAuth(func(rw http.ResponseWriter, r *http.Request, _ device.Device) {
		file, release, err := w.androidUpdateRepository().OpenCurrent(r.Context(), r.PathValue("id"))
		if err != nil {
			http.NotFound(rw, r)
			return
		}
		defer file.Close()
		_ = http.NewResponseController(rw).SetWriteDeadline(time.Now().Add(15 * time.Minute))
		rw.Header().Set("Content-Type", "application/vnd.android.package-archive")
		rw.Header().Set("Content-Disposition", "attachment; filename=quizlock-android-"+release.VersionName+".apk")
		http.ServeContent(rw, r, "client.apk", release.PublishedAt, file)
	}))
}
