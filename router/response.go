package router

import "net/http"

// EncoderWriter records when response encoding commits headers or body bytes.
// Use http.ResponseController for optional writer operations.
type EncoderWriter struct {
	http.ResponseWriter
	committed bool
}

// TrackEncoding wraps the response writer for a generated encoder call.
func TrackEncoding(w http.ResponseWriter) *EncoderWriter {
	return &EncoderWriter{ResponseWriter: w}
}

func (w *EncoderWriter) WriteHeader(status int) {
	if status >= 200 || status == http.StatusSwitchingProtocols {
		w.committed = true
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *EncoderWriter) Write(data []byte) (int, error) {
	w.committed = true
	return w.ResponseWriter.Write(data)
}

func (w *EncoderWriter) FlushError() error {
	err := http.NewResponseController(w.ResponseWriter).Flush()
	w.committed = w.committed || err == nil
	return err
}

func (w *EncoderWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// ErrorWriter lets the error handler write only while the response can still
// be replaced. After a partial response its writes are discarded.
func (w *EncoderWriter) ErrorWriter() http.ResponseWriter {
	if !w.committed {
		return w.ResponseWriter
	}
	return discardResponse{header: w.Header().Clone()}
}

type discardResponse struct{ header http.Header }

func (w discardResponse) Header() http.Header         { return w.header }
func (w discardResponse) WriteHeader(int)             {}
func (w discardResponse) Write(p []byte) (int, error) { return len(p), nil }
