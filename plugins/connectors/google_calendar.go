package connectors

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/codyconfer/starlog/internal/googleauth"
	"github.com/codyconfer/starlog/internal/timeline"
)

const googleCalendarID = "google-calendar"
const googleCalendarEventKind = "EVENT"

// GoogleCalendar fetches events from one configured Google Calendar.
type GoogleCalendar struct {
	calendarID  string
	tokenSource googleauth.Source
	client      *http.Client
}

func NewGoogleCalendar(calendarID, accessToken string) (GoogleCalendar, error) {
	if strings.TrimSpace(accessToken) == "" {
		return GoogleCalendar{}, fmt.Errorf("Google Calendar requires a calendar ID and OAuth access token")
	}
	return NewGoogleCalendarWithTokenSource(calendarID, googleauth.StaticSource(accessToken))
}

func NewGoogleCalendarWithTokenSource(calendarID string, source googleauth.Source) (GoogleCalendar, error) {
	if strings.TrimSpace(calendarID) == "" || source == nil {
		return GoogleCalendar{}, fmt.Errorf("google Calendar requires a calendar ID and OAuth token source")
	}
	return GoogleCalendar{calendarID: calendarID, tokenSource: source, client: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

func (g GoogleCalendar) ID() string { return googleCalendarID }

type googleCalendarEvent struct {
	ID          string    `json:"id"`
	Summary     string    `json:"summary"`
	Description string    `json:"description"`
	HTMLLink    string    `json:"htmlLink"`
	Status      string    `json:"status"`
	Updated     time.Time `json:"updated"`
	Start       struct {
		DateTime string `json:"dateTime"`
		Date     string `json:"date"`
	} `json:"start"`
	End struct {
		DateTime string `json:"dateTime"`
		Date     string `json:"date"`
	} `json:"end"`
}

func (g GoogleCalendar) endpoint() string {
	return "https://www.googleapis.com/calendar/v3/calendars/" + url.PathEscape(g.calendarID) + "/events"
}

func (g GoogleCalendar) itemPrefix() string {
	return g.ID() + ":" + base64.RawURLEncoding.EncodeToString([]byte(g.calendarID)) + ":"
}

func calendarEventTime(dateTime, date string) (time.Time, error) {
	if dateTime != "" {
		return time.Parse(time.RFC3339, dateTime)
	}
	if date != "" {
		return time.ParseInLocation("2006-01-02", date, time.UTC)
	}
	return time.Time{}, fmt.Errorf("Google Calendar event has no start or end time")
}

func (g GoogleCalendar) Fetch(ctx context.Context, from, to time.Time) ([]timeline.Item, error) {
	query := url.Values{
		"timeMin": {from.UTC().Format(time.RFC3339)}, "timeMax": {to.UTC().Format(time.RFC3339)},
		"singleEvents": {"true"}, "orderBy": {"startTime"}, "showDeleted": {"false"}, "maxResults": {"250"},
	}
	var items []timeline.Item
	for range 100 {
		endpoint := g.endpoint() + "?" + query.Encode()
		var page struct {
			Items         []googleCalendarEvent `json:"items"`
			NextPageToken string                `json:"nextPageToken"`
		}
		if err := g.request(ctx, endpoint, &page); err != nil {
			return nil, err
		}
		for _, event := range page.Items {
			if event.ID == "" || event.Status == "cancelled" {
				continue
			}
			start, err := calendarEventTime(event.Start.DateTime, event.Start.Date)
			if err != nil {
				continue
			}
			end, err := calendarEventTime(event.End.DateTime, event.End.Date)
			if err != nil || start.Before(from) || !start.Before(to) {
				continue
			}
			items = append(items, timeline.Item{
				ID: g.itemPrefix() + base64.RawURLEncoding.EncodeToString([]byte(event.ID)), Source: g.ID(),
				Kind: googleCalendarEventKind, SearchKeyword: "event", Title: event.Summary,
				Detail: strings.TrimSpace(event.Description), StartAt: start, EndAt: &end, UpdatedAt: &event.Updated,
				URL: event.HTMLLink, Status: event.Status,
			})
		}
		if page.NextPageToken == "" {
			return items, nil
		}
		query.Set("pageToken", page.NextPageToken)
	}
	return nil, fmt.Errorf("Google Calendar pagination limit exceeded")
}

func (g GoogleCalendar) request(ctx context.Context, endpoint string, dest any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	token, err := g.tokenSource.Token(ctx)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	resp, err := g.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Google Calendar API returned HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 4<<20)).Decode(dest)
}
