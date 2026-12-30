package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

//go:embed viewer.html
var template []byte

//go:embed viewer.css
var css []byte

//go:embed viewer.js
var js []byte

func render(report Report) ([]byte, error) {
	data, err := json.Marshal(report)
	if err != nil {
		return nil, err
	}
	page := bytes.Replace(template, []byte("{{CSS}}"), css, 1)
	page = bytes.Replace(page, []byte("{{JS}}"), js, 1)
	return bytes.Replace(page, []byte("{{DATA}}"), data, 1), nil
}

func writeHTML(name string, report Report) error {
	if !strings.HasSuffix(strings.ToLower(name), ".html") {
		return fmt.Errorf("use a new .html filename")
	}
	page, err := render(report)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = file.Write(page)
	closeErr := file.Close()
	if err != nil {
		return err
	}
	return closeErr
}
