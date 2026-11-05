package web

import (
	"html/template"
	"net/http"
)

func ClientStaticHandler() http.Handler { return staticHandler() }
func ClientPlayTemplate() (*template.Template, error) {
	return template.New("play").ParseFS(resources, "templates/play.html")
}
