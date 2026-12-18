package web

import "embed"

// Assets embeds the single-page Web UI and offline pixel fonts into llm-hubd.
//
//go:embed index.html style.css app.js assets/fonts/*
var Assets embed.FS
