package ui

import "embed"

//go:embed static/index.html
var pageHTML []byte

//go:embed static/style.css static/app.js
var pageAssets embed.FS
