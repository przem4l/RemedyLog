package mlclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/przem4l/remedylog/internal/requestid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

//go:generate mockgen -source=client.go -destination=mlmock/mock_mlclient.go -package=mlmock

type MLClient interface {
	CategorizeTicket(ctx context.Context, title, description string) (CategorizeResponse, error)
}

type Client struct {
	httpClient *http.Client
	baseURL    string
}

// NewClient initializes a new HTTP client for communicating with the Python ML categorization service.
func NewClient(baseURL string) *Client {
	return &Client{
		httpClient: &http.Client{
			Timeout: 5 * time.Second,
		},
		baseURL: baseURL,
	}
}

type categorizeRequest struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

type CategorizeResponse struct {
	Category              string   `json:"category"`
	Subcategory           *string  `json:"subcategory,omitempty"`
	CategoryConfidence    float64  `json:"category_confidence"`
	SubcategoryConfidence *float64 `json:"subcategory_confidence,omitempty"`
}

// CategorizeTicket sends the ticket title and description to the ML service to predict category and subcategory.
func (c *Client) CategorizeTicket(ctx context.Context, title, description string) (CategorizeResponse, error) {
	reqBody := categorizeRequest{
		Title:       title,
		Description: description,
	}
	jsonBody, err := json.Marshal(reqBody)
	if err != nil {
		return CategorizeResponse{}, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", c.baseURL+"/api/ml/categorize", bytes.NewBuffer(jsonBody))
	if err != nil {
		return CategorizeResponse{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	if reqID := requestid.FromContext(ctx); reqID != "" {
		req.Header.Set(requestid.Header, reqID)
	}
	otel.GetTextMapPropagator().Inject(ctx, propagation.HeaderCarrier(req.Header))

	res, err := c.httpClient.Do(req)
	if err != nil {
		return CategorizeResponse{}, err
	}
	defer res.Body.Close()

	if res.StatusCode != 200 {
		return CategorizeResponse{}, fmt.Errorf("ML service returned status: %d", res.StatusCode)
	}

	var mlRes CategorizeResponse
	decoder := json.NewDecoder(res.Body)
	if err := decoder.Decode(&mlRes); err != nil {
		return CategorizeResponse{}, err
	}

	return mlRes, nil
}
