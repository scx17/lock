package web

import (
	"embed"
	"html/template"
	"io/fs"
	"net/http"
)

//go:embed templates/*.html static/*
var resources embed.FS

func templates() (*template.Template, error) {
	return template.New("pages").ParseFS(resources, "templates/*.html")
}

func staticHandler() http.Handler {
	sub, _ := fs.Sub(resources, "static")
	return http.FileServer(http.FS(sub))
}
