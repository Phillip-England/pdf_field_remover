package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/form"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("/", handleIndex)
	mux.HandleFunc("/upload", handleUpload)
	mux.HandleFunc("/remove", handleRemove)
	mux.HandleFunc("/download/", handleDownload)

	fmt.Println("Server running at http://localhost:8080")
	if err := http.ListenAndServe(":8080", mux); err != nil {
		fmt.Fprintf(os.Stderr, "server error: %v\n", err)
		os.Exit(1)
	}
}

func handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html")
	fmt.Fprint(w, indexHTML)
}

func handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	r.ParseMultipartForm(50 << 20) // 50MB max
	file, header, err := r.FormFile("pdf")
	if err != nil {
		http.Error(w, "failed to read uploaded file", http.StatusBadRequest)
		return
	}
	defer file.Close()

	tmpDir, err := os.MkdirTemp("", "pdfremover-")
	if err != nil {
		http.Error(w, "server error", http.StatusInternalServerError)
		return
	}

	tmpPath := filepath.Join(tmpDir, header.Filename)
	dst, err := os.Create(tmpPath)
	if err != nil {
		http.Error(w, "server error", http.StatusInternalServerError)
		return
	}
	defer dst.Close()

	if _, err := io.Copy(dst, file); err != nil {
		http.Error(w, "server error", http.StatusInternalServerError)
		return
	}
	dst.Close()

	fields, err := listFormFields(tmpPath)
	if err != nil {
		http.Error(w, fmt.Sprintf("failed to read form fields: %v", err), http.StatusBadRequest)
		return
	}

	var fieldNames []string
	for _, f := range fields {
		fieldNames = append(fieldNames, f.Name)
	}

	w.Header().Set("Content-Type", "text/html")
	fmt.Fprint(w, renderFieldSelection(header.Filename, tmpPath, fieldNames))
}

func handleRemove(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	r.ParseForm()
	srcPath := r.FormValue("src_path")
	filename := r.FormValue("filename")
	fieldsToRemove := r.Form["fields"]

	if srcPath == "" || filename == "" || len(fieldsToRemove) == 0 {
		http.Error(w, "missing required parameters", http.StatusBadRequest)
		return
	}

	if _, err := os.Stat(srcPath); os.IsNotExist(err) {
		http.Error(w, "source file not found, please re-upload", http.StatusBadRequest)
		return
	}

	outDir := filepath.Dir(srcPath)
	outPath := filepath.Join(outDir, "output_"+filename)

	if err := removeFormFields(srcPath, outPath, fieldsToRemove); err != nil {
		http.Error(w, fmt.Sprintf("failed to remove fields: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html")
	fmt.Fprint(w, renderDownloadPage(filename, outPath, fieldsToRemove))
}

func handleDownload(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Query().Get("path")
	filename := r.URL.Query().Get("filename")
	if path == "" || filename == "" {
		http.Error(w, "missing parameters", http.StatusBadRequest)
		return
	}

	// Only allow downloading from temp directories
	if !strings.HasPrefix(path, os.TempDir()) {
		http.Error(w, "invalid path", http.StatusForbidden)
		return
	}

	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Content-Type", "application/pdf")
	http.ServeFile(w, r, path)
}

func listFormFields(pdfPath string) ([]form.Field, error) {
	f, err := os.Open(pdfPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return api.FormFields(f, nil)
}

func removeFormFields(srcPath, outPath string, fieldNames []string) error {
	return api.RemoveFormFieldsFile(srcPath, outPath, fieldNames, nil)
}

func renderFieldSelection(filename, tmpPath string, fields []string) string {
	if len(fields) == 0 {
		return fmt.Sprintf(`<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>PDF Field Remover</title>
    <style>%s</style>
</head>
<body>
    <div class="container">
        <h1>PDF Field Remover</h1>
        <div class="card">
            <p>No form fields found in <strong>%s</strong>.</p>
            <a href="/" class="btn">Upload Another PDF</a>
        </div>
    </div>
</body>
</html>`, css, filename)
	}

	var fieldCheckboxes strings.Builder
	for _, f := range fields {
		fieldCheckboxes.WriteString(fmt.Sprintf(`
            <label class="field-item">
                <input type="checkbox" name="fields" value="%s">
                <span class="field-name">%s</span>
            </label>`, f, f))
	}

	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>PDF Field Remover</title>
    <style>%s</style>
</head>
<body>
    <div class="container">
        <h1>PDF Field Remover</h1>
        <div class="card">
            <h2>%s</h2>
            <p>Found <strong>%d</strong> form field(s). Select the ones you want to remove:</p>
            <form method="POST" action="/remove">
                <input type="hidden" name="src_path" value="%s">
                <input type="hidden" name="filename" value="%s">
                <div class="select-actions">
                    <button type="button" onclick="toggleAll(true)" class="btn-small">Select All</button>
                    <button type="button" onclick="toggleAll(false)" class="btn-small">Deselect All</button>
                </div>
                <div class="field-list">%s
                </div>
                <button type="submit" class="btn">Remove Selected Fields</button>
            </form>
        </div>
    </div>
    <script>
        function toggleAll(checked) {
            document.querySelectorAll('input[name="fields"]').forEach(cb => cb.checked = checked);
        }
    </script>
</body>
</html>`, css, filename, len(fields), tmpPath, filename, fieldCheckboxes.String())
}

func renderDownloadPage(filename, outPath string, removed []string) string {
	var list strings.Builder
	for _, f := range removed {
		list.WriteString(fmt.Sprintf("<li>%s</li>", f))
	}

	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>PDF Field Remover</title>
    <style>%s</style>
</head>
<body>
    <div class="container">
        <h1>PDF Field Remover</h1>
        <div class="card">
            <h2>Done!</h2>
            <p>Removed %d field(s) from <strong>%s</strong>:</p>
            <ul class="removed-list">%s</ul>
            <a href="/download/?path=%s&filename=%s" class="btn">Download Modified PDF</a>
            <a href="/" class="btn btn-secondary">Process Another PDF</a>
        </div>
    </div>
</body>
</html>`, css, len(removed), filename, list.String(), outPath, "modified_"+filename)
}

const css = `
    * { margin: 0; padding: 0; box-sizing: border-box; }
    body { font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif; background: #f0f2f5; min-height: 100vh; padding: 2rem; }
    .container { max-width: 700px; margin: 0 auto; }
    h1 { text-align: center; margin-bottom: 1.5rem; color: #1a1a2e; font-size: 1.8rem; }
    .card { background: #fff; border-radius: 12px; padding: 2rem; box-shadow: 0 2px 12px rgba(0,0,0,0.08); }
    h2 { color: #333; margin-bottom: 0.5rem; font-size: 1.2rem; word-break: break-all; }
    p { color: #555; margin-bottom: 1rem; line-height: 1.5; }
    .upload-area { border: 2px dashed #ccc; border-radius: 8px; padding: 3rem 2rem; text-align: center; cursor: pointer; transition: border-color 0.2s, background 0.2s; margin-bottom: 1rem; }
    .upload-area:hover, .upload-area.dragover { border-color: #4a6cf7; background: #f8f9ff; }
    .upload-area input { display: none; }
    .upload-area p { font-size: 1.1rem; color: #777; }
    .btn { display: inline-block; background: #4a6cf7; color: #fff; border: none; padding: 0.75rem 1.5rem; border-radius: 8px; font-size: 1rem; cursor: pointer; text-decoration: none; text-align: center; transition: background 0.2s; margin-top: 0.5rem; }
    .btn:hover { background: #3a5ce5; }
    .btn-secondary { background: #6c757d; margin-left: 0.5rem; }
    .btn-secondary:hover { background: #5a6268; }
    .btn-small { background: #e9ecef; color: #333; border: none; padding: 0.4rem 0.8rem; border-radius: 6px; font-size: 0.85rem; cursor: pointer; transition: background 0.2s; }
    .btn-small:hover { background: #dee2e6; }
    .select-actions { display: flex; gap: 0.5rem; margin-bottom: 0.75rem; }
    .field-list { max-height: 400px; overflow-y: auto; border: 1px solid #e9ecef; border-radius: 8px; margin-bottom: 1rem; }
    .field-item { display: flex; align-items: center; padding: 0.75rem 1rem; border-bottom: 1px solid #f0f0f0; cursor: pointer; transition: background 0.15s; }
    .field-item:last-child { border-bottom: none; }
    .field-item:hover { background: #f8f9ff; }
    .field-item input { margin-right: 0.75rem; width: 18px; height: 18px; cursor: pointer; }
    .field-name { font-family: "SF Mono", Monaco, Consolas, monospace; font-size: 0.9rem; color: #333; }
    .removed-list { list-style: none; margin: 0.5rem 0 1rem; }
    .removed-list li { padding: 0.4rem 0.75rem; font-family: "SF Mono", Monaco, Consolas, monospace; font-size: 0.9rem; color: #c0392b; }
    .removed-list li::before { content: "✕ "; }
    #file-name { margin-top: 0.5rem; font-size: 0.9rem; color: #333; }
`

const indexHTML = `<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>PDF Field Remover</title>
    <style>` + css + `</style>
</head>
<body>
    <div class="container">
        <h1>PDF Field Remover</h1>
        <div class="card">
            <form method="POST" action="/upload" enctype="multipart/form-data" id="upload-form">
                <div class="upload-area" id="drop-zone" onclick="document.getElementById('pdf-input').click()">
                    <p>Click or drag a PDF file here</p>
                    <input type="file" name="pdf" id="pdf-input" accept=".pdf">
                    <div id="file-name"></div>
                </div>
                <button type="submit" class="btn" id="submit-btn" disabled>Upload & List Fields</button>
            </form>
        </div>
    </div>
    <script>
        const input = document.getElementById('pdf-input');
        const dropZone = document.getElementById('drop-zone');
        const fileNameDiv = document.getElementById('file-name');
        const submitBtn = document.getElementById('submit-btn');

        input.addEventListener('change', () => {
            if (input.files.length > 0) {
                fileNameDiv.textContent = input.files[0].name;
                submitBtn.disabled = false;
            }
        });

        dropZone.addEventListener('dragover', e => { e.preventDefault(); dropZone.classList.add('dragover'); });
        dropZone.addEventListener('dragleave', () => dropZone.classList.remove('dragover'));
        dropZone.addEventListener('drop', e => {
            e.preventDefault();
            dropZone.classList.remove('dragover');
            if (e.dataTransfer.files.length > 0 && e.dataTransfer.files[0].type === 'application/pdf') {
                input.files = e.dataTransfer.files;
                fileNameDiv.textContent = input.files[0].name;
                submitBtn.disabled = false;
            }
        });
    </script>
</body>
</html>`
