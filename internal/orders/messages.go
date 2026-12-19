package orders

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// Message is an inbox entry of machinery-order-service (#73): one phase
// change of an order, for its owner or orderer. Read is per caller.
type Message struct {
	ID          string    `json:"id"`
	OrderID     string    `json:"orderId"`
	Recipient   string    `json:"recipient"`
	RequestedBy string    `json:"requestedBy,omitempty"`
	Phase       string    `json:"phase"`
	Title       string    `json:"title"`
	Text        string    `json:"text"`
	Severity    string    `json:"severity,omitempty"`
	URL         string    `json:"url,omitempty"`
	Time        time.Time `json:"time"`
	Read        bool      `json:"read"`
}

// Messages lists the caller's inbox: view mine (default), group or all
// (admins); unread only the ones the caller has not read.
func (c *Client) Messages(view string, unread bool) ([]Message, error) {
	q := url.Values{}
	if view != "" {
		q.Set("view", view)
	}
	if unread {
		q.Set("unread", "true")
	}
	path := "/api/v1/messages"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	raw, err := c.do(http.MethodGet, path, nil, http.StatusOK)
	if err != nil {
		return nil, err
	}
	var list struct {
		Items []Message `json:"items"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, fmt.Errorf("order service: decoding messages: %w", err)
	}
	return list.Items, nil
}

// MarkRead marks one message read for the caller.
func (c *Client) MarkRead(id string) (*Message, error) {
	raw, err := c.do(http.MethodPost, "/api/v1/messages/"+url.PathEscape(id)+"/read", nil, http.StatusOK)
	if err != nil {
		return nil, err
	}
	var m Message
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("order service: decoding a message: %w", err)
	}
	return &m, nil
}
