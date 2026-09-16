package store

import (
	"fmt"

	"github.com/Sreenivas-Sadhu-Prabhakara/parsegap/backend/domain"
)

// The three made-up runs the demonstration seed carries.
//
// They live here, in Go, rather than in the SQL, because two things have to read
// them: scripts/gendemo, which writes db/seed/demo.sql, and
// TestDemoSeedIsWhatTheAppProduces, which re-derives every count and every
// finding in that file from these texts and fails if they have drifted apart.
//
// Each one shows something the report has to be able to say:
//
//	SAMPLE-0001  an ordinary run: most lines covered, some falling through in
//	             two shapes, one declared field that never arrives, one pattern
//	             that compiled and never fired.
//	SAMPLE-0002  two patterns that cannot be built here -- one because it uses
//	             an Oniguruma shorthand this engine does not have, one because it
//	             names a pattern the library does not carry. Neither is counted
//	             as dead weight, and the coverage figure says out loud that it is
//	             a figure about the patterns that ran.
//	SAMPLE-0003  a configuration with a conditional in it, which carries no
//	             coverage figure at all.
//
// Every address is in 10.0.0.0/8 and every name says sample, so no row here can
// be mistaken for somebody's own traffic.
type DemoSample struct {
	Reference      string
	Title          string
	Note           string
	PatternSetName string
	LogName        string
	RunDate        string
	Library        string
	PatternSetText string
	LogText        string
}

// DemoSamples is the three of them, in the order the seed writes them.
var DemoSamples = []DemoSample{
	{
		Reference:      domain.SampleReferencePrefix + "0001",
		Title:          "Sample: an access log against a three-pattern set",
		Note:           "Most lines covered; two fall-through shapes; one declared field that never arrives; one pattern that compiled and never fired.",
		PatternSetName: "sample-nginx.conf",
		LogName:        "sample-access.log",
		RunDate:        "2026-09-16",
		Library:        domain.LibraryECSv1,
		PatternSetText: samplePatternSet1,
		LogText:        sampleLog1,
	},
	{
		Reference:      domain.SampleReferencePrefix + "0002",
		Title:          "Sample: two patterns this engine cannot build",
		Note:           "One uses %{RUUID}, whose definition is \\h{32}; one names a pattern the library does not carry. Neither is reported as dead weight.",
		PatternSetName: "sample-service-patterns.txt",
		LogName:        "sample-service.log",
		RunDate:        "2026-09-16",
		Library:        domain.LibraryECSv1,
		PatternSetText: samplePatternSet2,
		LogText:        sampleLog2,
	},
	{
		Reference:      domain.SampleReferencePrefix + "0003",
		Title:          "Sample: a configuration with a conditional in it",
		Note:           "A branch decides which lines reach grok, so this run carries no coverage figure at all.",
		PatternSetName: "sample-conditional.conf",
		LogName:        "sample-service.log",
		RunDate:        "2026-09-16",
		Library:        domain.LibraryECSv1,
		PatternSetText: samplePatternSet3,
		LogText:        sampleLog2,
	},
}

const samplePatternSet1 = `filter {
  grok {
    match => { "message" => [
      "%{IPORHOST:[source][address]} - %{NOTSPACE:[user][name]} \[%{HTTPDATE:timestamp}\] \"%{WORD:[http][request][method]} %{NOTSPACE:[url][original]} HTTP/%{NUMBER:[http][version]}\" %{NUMBER:[http][response][status_code]:int} %{NUMBER:[http][response][body][bytes]:int}(?: \"%{NOTSPACE:[http][request][referrer]}\")?",
      "%{TIMESTAMP_ISO8601:timestamp} \[%{LOGLEVEL:[log][level]}\] %{GREEDYDATA:[error][message]}",
      "%{SYSLOGTIMESTAMP:timestamp} %{SYSLOGHOST:[host][hostname]} %{DATA:[process][name]}: %{GREEDYDATA:message}"
    ] }
  }
}
`

const sampleLog1 = `10.0.0.7 - - [16/Sep/2026:10:00:01 +0000] "GET /index.html HTTP/1.1" 200 4096
10.0.0.8 - - [16/Sep/2026:10:00:02 +0000] "POST /api/orders HTTP/1.1" 201 512
10.0.0.9 - - [16/Sep/2026:10:00:03 +0000] "GET /static/app.css HTTP/1.1" 200 8192
10.0.0.7 - - [16/Sep/2026:10:00:04 +0000] "GET /missing HTTP/1.1" 404 128
2026-09-16T10:00:05Z [error] sample upstream timed out while reading response header
2026-09-16T10:00:06Z [warn] sample worker process exited on signal 9
10.0.0.11 - - [16/Sep/2026:10:00:07 +0000] "GET /index.html HTTP/1.1" 200 4096
sample-health-check ok
sample-health-check ok
{"ts":"2026-09-16T10:00:09Z","level":"info","msg":"sample cache warmed"}
`

const samplePatternSet2 = `# One expression per line, tried in order, first match wins.
%{TIMESTAMP_ISO8601:timestamp} %{LOGLEVEL:[log][level]} %{RUUID:[trace][id]} %{GREEDYDATA:message}
%{TIMESTAMP_ISO8601:timestamp} %{LOGLEVEL:[log][level]} %{GREEDYDATA:message}
%{SAMPLE_NOT_A_REAL_PATTERN:[thing][id]} %{GREEDYDATA:message}
`

const sampleLog2 = `2026-09-16T11:00:01Z INFO 0a1b2c3d4e5f60718293a4b5c6d7e8f9 sample order accepted
2026-09-16T11:00:02Z WARN 0a1b2c3d4e5f60718293a4b5c6d7e8fa sample retrying payment
2026-09-16T11:00:03Z ERROR 0a1b2c3d4e5f60718293a4b5c6d7e8fb sample gateway refused
`

const samplePatternSet3 = `filter {
  if [service] == "sample-checkout" {
    grok {
      match => { "message" => "%{TIMESTAMP_ISO8601:timestamp} %{LOGLEVEL:[log][level]} %{GREEDYDATA:message}" }
    }
  }
}
`

// demoCorpus is the finding corpus the samples are evaluated against: every code
// active, with the tier the reference seed gives it. It carries no wording,
// because db/seed/demo.sql takes each finding's title and what it leaves open
// from the finding_rule row it names rather than repeating them.
func demoCorpus() domain.RuleSet {
	rules := make([]domain.FindingRule, 0, len(domain.AllFindingCodes))
	for i, code := range domain.AllFindingCodes {
		rules = append(rules, domain.FindingRule{
			ID:         int64(i + 1),
			Code:       code,
			Title:      "set from finding_rule",
			Tier:       domain.ShippedTierFor(code),
			LeavesOpen: "set from finding_rule",
			Active:     true,
			Source:     domain.SourceSeed,
		})
	}
	return domain.NewRuleSet(rules)
}

// EvaluateDemoSample runs one sample against the shipped library, exactly as the
// binary would.
func EvaluateDemoSample(s DemoSample) (domain.Report, error) {
	lib, err := ShippedLibrary(s.Library)
	if err != nil {
		return domain.Report{}, err
	}
	if lib.Len() == 0 {
		return domain.Report{}, fmt.Errorf("the %s library is empty", s.Library)
	}
	return domain.Evaluate(domain.EvaluateInput{
		PatternSetText: s.PatternSetText,
		PatternSetName: s.PatternSetName,
		LogText:        s.LogText,
		LogName:        s.LogName,
		Library:        lib,
		Corpus:         demoCorpus(),
		Settings:       domain.DefaultRunSettings(),
	}), nil
}
