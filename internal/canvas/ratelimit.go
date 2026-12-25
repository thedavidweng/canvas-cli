package canvas

import (
	"math"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"
)

// CaptureRateMeta reads rate-limit headers from a response.
func CaptureRateMeta(resp *http.Response) *RateLimit {
	meta := &RateLimit{}

	if cost := headerValue(resp.Header, "X-Request-Cost"); cost != "" {
		if v, err := strconv.ParseFloat(cost, 64); err == nil {
			meta.RequestCost = v
		}
	}

	if remaining := headerValue(resp.Header, "X-Rate-Limit-Remaining"); remaining != "" {
		if v, err := strconv.ParseFloat(remaining, 64); err == nil {
			meta.Remaining = v
		}
	}

	return meta
}

// ShouldRetry determines if a request should be retried and calculates the backoff delay.
// It returns true if the response indicates a retryable condition and the attempt count
// hasn't exceeded maxRetries.
func ShouldRetry(resp *http.Response, attempt, maxRetries int) (bool, time.Duration) {
	if attempt >= maxRetries {
		return false, 0
	}

	var retryAfterDuration time.Duration
	if ra := headerValue(resp.Header, "Retry-After"); ra != "" {
		if seconds, err := strconv.Atoi(ra); err == nil {
			retryAfterDuration = time.Duration(seconds) * time.Second
		}
	}

	switch {
	case resp.StatusCode == 429:
		if retryAfterDuration > 0 {
			return true, retryAfterDuration
		}
		return true, backoffDelay(attempt)

	case resp.StatusCode == 403:
		if remaining := headerValue(resp.Header, "X-Rate-Limit-Remaining"); remaining == "0" {
			if retryAfterDuration > 0 {
				return true, retryAfterDuration
			}
			return true, backoffDelay(attempt)
		}
		return false, 0

	case resp.StatusCode >= 500 && resp.StatusCode <= 599:
		if retryAfterDuration > 0 {
			return true, retryAfterDuration
		}
		return true, backoffDelay(attempt)

	default:
		return false, 0
	}
}

// backoffDelay calculates a bounded exponential backoff with jitter.
// Base delay is 1 second, max is 30 seconds.
func backoffDelay(attempt int) time.Duration {
	base := float64(time.Second)
	maxDelay := float64(30 * time.Second)

	delay := maxDelay
	if attempt < 0 {
		delay = base * math.Pow(2, float64(attempt))
	} else if attempt < 5 {
		delay = base * float64(int64(1)<<attempt)
	}

	jitter := rand.Float64() * delay * 0.25
	return time.Duration(delay + jitter)
}

func headerValue(header http.Header, key string) string {
	values := header[key]
	if len(values) == 0 {
		return ""
	}
	return values[0]
}
