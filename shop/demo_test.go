package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// secrets finds what the services leaked in the logs that skipped Parda. The
// patterns know how these services write their logs, so they don't depend on
// Parda to find anything.
var secrets = map[string]*regexp.Regexp{
	"card in an error":        regexp.MustCompile(`card (\d[\d ]+\d) declined`),
	"Aadhaar in a message":    regexp.MustCompile(`aadhaar (\d{4} \d{4} \d{4})`),
	"Aadhaar in a body":       regexp.MustCompile(`"aadhaar_number":"([\d ]+)"`),
	"PAN in a body":           regexp.MustCompile(`"pan":"(\w+)"`),
	"PAN in a message":        regexp.MustCompile(`PAN (\w+) does not match`),
	"OTP in a body":           regexp.MustCompile(`("otp":"\d+")`),
	"bearer token in headers": regexp.MustCompile(`Bearer (\w+)`),
	"cookie in headers":       regexp.MustCompile(`sid=(\w+)`),
}

// TestDemo checks a running demo: docker compose up, then
//
//	GRAFANA_URL=http://localhost:3000 go test ./... -run Demo -v
func TestDemo(t *testing.T) {
	base := os.Getenv("GRAFANA_URL")
	if base == "" {
		t.Skip("set GRAFANA_URL to test a running demo")
	}

	// Wait until every kind of leak has happened a few times.
	leaked := map[string][]string{}
	waitFor(t, func() error {
		raw := strings.Join(logs(t, base, "without-parda"), "\n")
		for name, re := range secrets {
			leaked[name] = nil
			for _, m := range re.FindAllStringSubmatch(raw, -1) {
				leaked[name] = append(leaked[name], m[1])
			}
			if len(leaked[name]) < 5 {
				return fmt.Errorf("only %d of %s so far", len(leaked[name]), name)
			}
		}
		return nil
	})
	time.Sleep(5 * time.Second) // for the other copy of the newest logs

	clean := strings.Join(logs(t, base, "with-parda"), "\n")
	for name, values := range leaked {
		t.Logf("%-24s %d leaked without Parda", name, len(values))
		for _, v := range values {
			if strings.Contains(clean, v) {
				t.Errorf("%s got through Parda: %s", name, v)
			}
		}
	}
	for _, want := range []string{"card XXXX", "aadhaar XXXX XXXX", "[REDACTED:auth_header]", `"otp":"[REDACTED:field]"`} {
		if !strings.Contains(clean, want) {
			t.Errorf("the logs lack %q", want)
		}
	}

	settled := regexp.MustCompile(`UPI txn \d{12} settled`)
	if kept, all := len(settled.FindAllString(clean, -1)), strings.Count(clean, "UPI txn"); kept == 0 || kept != all {
		t.Errorf("%d of %d UPI references are readable", kept, all)
	} else {
		t.Logf("all %d UPI references are readable", kept)
	}

	checkTraces(t, base)
	checkMetric(t, base)
}

func checkTraces(t *testing.T, base string) {
	var found struct{ Traces []struct{ TraceID string } }
	getJSON(t, base+"/api/datasources/proxy/uid/tempo/api/search?limit=20&tags="+url.QueryEscape("service.name=kyc-api"), &found)
	masked := 0
	for _, tr := range found.Traces {
		var trace json.RawMessage
		getJSON(t, base+"/api/datasources/proxy/uid/tempo/api/traces/"+tr.TraceID, &trace)
		if m := regexp.MustCompile(`aadhaar=\d{4}`).Find(trace); m != nil {
			t.Errorf("trace %s contains %s", tr.TraceID, m)
		}
		if strings.Contains(string(trace), "aadhaar=XXXX") {
			masked++
		}
	}
	if masked == 0 {
		t.Errorf("none of %d traces has a masked URL", len(found.Traces))
	}
	t.Logf("%d of %d traces had an Aadhaar number in a URL, now masked", masked, len(found.Traces))
}

func checkMetric(t *testing.T, base string) {
	var res struct {
		Data struct {
			Result []struct {
				Metric map[string]string
				Value  [2]any
			}
		}
	}
	getJSON(t, base+"/api/datasources/proxy/uid/prometheus/api/v1/query?query="+
		url.QueryEscape("sum by (service) (otelcol_processor_parda_findings_total)"), &res)
	var services []string
	for _, r := range res.Data.Result {
		services = append(services, r.Metric["service"])
		t.Logf("%s: %v findings", r.Metric["service"], r.Value[1])
	}
	for _, want := range []string{"payments-api", "kyc-api", "bank-gateway"} {
		if !slices.Contains(services, want) {
			t.Errorf("the metric has no findings for %s", want)
		}
	}
}

// logs returns the newest log lines with all their attributes.
func logs(t *testing.T, base, namespace string) []string {
	var res struct {
		Data struct {
			Result []struct {
				Stream map[string]string
				Values [][2]string
			}
		}
	}
	getJSON(t, base+"/api/datasources/proxy/uid/loki/loki/api/v1/query_range?limit=5000&since=10m&query="+
		url.QueryEscape(`{service_namespace="`+namespace+`"}`), &res)
	var out []string
	for _, s := range res.Data.Result {
		for _, v := range s.Stream {
			out = append(out, v)
		}
		for _, v := range s.Values {
			out = append(out, v[1])
		}
	}
	return out
}

func getJSON(t *testing.T, address string, into any) {
	t.Helper()
	waitFor(t, func() error {
		res, err := http.Get(address)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		body, err := io.ReadAll(res.Body)
		if err != nil {
			return err
		}
		if res.StatusCode != http.StatusOK {
			return fmt.Errorf("%s: %s", res.Status, body)
		}
		return json.Unmarshal(body, into)
	})
}

func waitFor(t *testing.T, try func() error) {
	t.Helper()
	var err error
	for deadline := time.Now().Add(2 * time.Minute); time.Now().Before(deadline); time.Sleep(2 * time.Second) {
		if err = try(); err == nil {
			return
		}
	}
	t.Fatalf("gave up: %v", err)
}
