package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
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

func TestGeminiFunctionResponseWrapsListInObject(t *testing.T) {
	response := geminiFunctionResponse([]map[string]any{{"name": "Tea", "stock": 4}})
	encoded, err := json.Marshal(map[string]any{"functionResponse": map[string]any{
		"name": "search_products", "response": response,
	}})
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		FunctionResponse struct {
			Response map[string]any `json:"response"`
		} `json:"functionResponse"`
	}
	if err := json.Unmarshal(encoded, &payload); err != nil {
		t.Fatal(err)
	}
	if _, ok := payload.FunctionResponse.Response["items"].([]any); !ok {
		t.Fatalf("function response payload = %s, want response.items to be an array inside an object", encoded)
	}
}

func TestAssistantChatFailureMessage(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		want       string
	}{
		{name: "invalid request without structured detail", statusCode: http.StatusBadRequest, want: "Check the backend error log for details"},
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

func TestAssistantChatFailureMessageIncludesSafeGemini400Detail(t *testing.T) {
	got := assistantChatFailureMessage(&geminiAPIError{
		statusCode: http.StatusBadRequest,
		body:       `{"error":{"message":"Unknown field: parameters"},"secret":"must not appear"}`,
	})
	if !strings.Contains(got, "Unknown field: parameters") {
		t.Fatalf("assistantChatFailureMessage() = %q, want the provider's validation detail", got)
	}
	if strings.Contains(got, "must not appear") || strings.Contains(got, "secret") {
		t.Fatalf("assistantChatFailureMessage() exposed unrelated provider response data: %q", got)
	}
}
