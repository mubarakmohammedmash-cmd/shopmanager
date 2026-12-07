package main

import (
	"encoding/base64"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPrepareAssistantAttachments(t *testing.T) {
	tests := []struct {
		name        string
		attachment  assistantAttachment
		wantMIME    string
		wantErrText string
	}{
		{
			name:       "image",
			attachment: assistantAttachment{Name: "receipt.png", Data: base64.StdEncoding.EncodeToString([]byte("image"))},
			wantMIME:   "image/png",
		},
		{
			name:       "PDF",
			attachment: assistantAttachment{Name: "report.pdf", Data: base64.StdEncoding.EncodeToString([]byte("pdf"))},
			wantMIME:   "application/pdf",
		},
		{
			name:        "unsupported type",
			attachment:  assistantAttachment{Name: "program.exe", Data: base64.StdEncoding.EncodeToString([]byte("data"))},
			wantErrText: "unsupported attachment type",
		},
		{
			name:        "invalid base64",
			attachment:  assistantAttachment{Name: "notes.txt", Data: "not-base64!"},
			wantErrText: "could not be decoded",
		},
		{
			name:        "oversized",
			attachment:  assistantAttachment{Name: "large.txt", Data: base64.StdEncoding.EncodeToString(make([]byte, maxAssistantAttachmentSize+1))},
			wantErrText: "4 MB or smaller",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			attachments, err := prepareAssistantAttachments([]assistantAttachment{test.attachment})
			if test.wantErrText != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantErrText) {
					t.Fatalf("prepareAssistantAttachments() error = %v, want containing %q", err, test.wantErrText)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(attachments) != 1 || attachments[0].MIMEType != test.wantMIME {
				t.Fatalf("prepared attachment = %+v, want MIME %q", attachments, test.wantMIME)
			}
		})
	}
}

func TestAssistantResponsesInputIncludesFiles(t *testing.T) {
	messages := []assistantMessage{
		{Role: "user", Content: "What is in this image and PDF?"},
	}
	attachments := []preparedAssistantAttachment{
		{Name: "photo.jpg", MIMEType: "image/jpeg", Data: []byte("photo")},
		{Name: "report.pdf", MIMEType: "application/pdf", Data: []byte("document")},
	}
	input := assistantResponsesInput(messages, attachments)
	encoded, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	text := string(encoded)
	for _, expected := range []string{
		`"type":"input_image"`,
		`"type":"input_file"`,
		`"filename":"report.pdf"`,
		"data:image/jpeg;base64,",
		"data:application/pdf;base64,",
	} {
		if !strings.Contains(text, expected) {
			t.Errorf("Responses input is missing %q: %s", expected, text)
		}
	}
}

func TestGeminiContentsSkipsAssistantWelcomeBeforeFirstUser(t *testing.T) {
	contents := geminiContents([]assistantMessage{
		{Role: "assistant", Content: "Hi! I can help with your shop."},
		{Role: "user", Content: "What is 2 + 2?"},
	}, nil)
	if len(contents) != 1 || contents[0]["role"] != "user" {
		t.Fatalf("Gemini contents = %#v, want only the first user turn", contents)
	}
	parts, ok := contents[0]["parts"].([]map[string]any)
	if !ok || len(parts) != 1 || parts[0]["text"] != "What is 2 + 2?" {
		t.Fatalf("Gemini user turn parts = %#v, want the actual user question", contents[0]["parts"])
	}
}

func TestAssistantChatFailureMessage(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		want       string
	}{
		{name: "invalid request", statusCode: http.StatusBadRequest, want: "check the model and tool configuration"},
		{name: "access denied", statusCode: http.StatusForbidden, want: "check the API key, permissions, and billing"},
		{name: "missing model", statusCode: http.StatusNotFound, want: "check GEMINI_MODEL"},
		{name: "quota", statusCode: http.StatusTooManyRequests, want: "out of quota"},
		{name: "upstream outage", statusCode: http.StatusBadGateway, want: "temporarily unavailable"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := assistantChatFailureMessage(&geminiAPIError{statusCode: test.statusCode, body: "private provider detail"})
			if !strings.Contains(got, test.want) {
				t.Errorf("assistantChatFailureMessage() = %q, want it to contain %q", got, test.want)
			}
			if strings.Contains(got, "private provider detail") {
				t.Errorf("assistantChatFailureMessage() exposed provider response: %q", got)
			}
		})
	}
}

func TestRequestGeminiTranscription(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("transcription method = %s, want POST", r.Method)
		}
		if r.Header.Get("x-goog-api-key") != "test-key" {
			t.Errorf("transcription API key header = %q", r.Header.Get("x-goog-api-key"))
		}
		var request struct {
			Contents []struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"contents"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode transcription request: %v", err)
		}
		if len(request.Contents) != 1 || len(request.Contents[0].Parts) != 2 {
			t.Errorf("unexpected transcription request contents: %+v", request.Contents)
			return
		}
		if !strings.Contains(request.Contents[0].Parts[0].Text, "return an empty response") ||
			!strings.Contains(request.Contents[0].Parts[0].Text, "Do not infer") {
			t.Errorf("transcription prompt does not require abstaining from unclear speech: %q", request.Contents[0].Parts[0].Text)
		}
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"text":"hello ShopManager"}]}}]}`))
	}))
	defer server.Close()

	originalURL := assistantGeminiAPIURL
	assistantGeminiAPIURL = server.URL
	t.Cleanup(func() { assistantGeminiAPIURL = originalURL })

	transcription, err := requestGeminiTranscription(
		t.Context(), "test-key", "voice.webm", []byte("audio bytes"),
	)
	if err != nil {
		t.Fatal(err)
	}
	if transcription.Text != "hello ShopManager" {
		t.Fatalf("transcription text = %q, want hello ShopManager", transcription.Text)
	}
}

func TestAssistantTranscribeRejectsUnsupportedAudio(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "test-key")
	var body strings.Builder
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("audio", "script.exe")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte("not audio"))
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/assistant/transcribe", strings.NewReader(body.String()))
	request.Header.Set("Content-Type", writer.FormDataContentType())
	response := httptest.NewRecorder()

	assistantTranscribe(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("unsupported audio status = %d, want %d", response.Code, http.StatusBadRequest)
	}
}

func TestRequestGeminiSpeech(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("speech method = %s, want POST", r.Method)
		}
		if r.Header.Get("x-goog-api-key") != "test-key" {
			t.Errorf("speech API key header = %q", r.Header.Get("x-goog-api-key"))
		}
		var request struct {
			GenerationConfig map[string]any `json:"generationConfig"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode speech request: %v", err)
		}
		if _, ok := request.GenerationConfig["speechConfig"]; !ok {
			t.Errorf("missing Gemini speech config: %+v", request.GenerationConfig)
		}
		_, _ = w.Write([]byte(`{"candidates":[{"content":{"parts":[{"inlineData":{"mimeType":"audio/L16;codec=pcm;rate=24000","data":"AQIDBA=="}}]}}]}`))
	}))
	defer server.Close()

	originalURL := assistantGeminiAPIURL
	assistantGeminiAPIURL = server.URL
	t.Cleanup(func() { assistantGeminiAPIURL = originalURL })
	t.Setenv("GEMINI_TTS_MODEL", "")

	audio, contentType, err := requestGeminiSpeech(t.Context(), "test-key", "Hello there", "cedar")
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "audio/wav" {
		t.Fatalf("speech content type = %q, want audio/wav", contentType)
	}
	if string(audio[:4]) != "RIFF" || string(audio[8:12]) != "WAVE" {
		t.Fatalf("speech audio does not have a WAV header: %q", audio[:12])
	}
	if string(audio[44:]) != string([]byte{1, 2, 3, 4}) {
		t.Fatalf("WAV PCM payload = %v, want [1 2 3 4]", audio[44:])
	}
}
