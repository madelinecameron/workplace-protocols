package metriclabels_test

import (
	"fmt"

	"github.com/madelinecameron/workplace-protocols/metriclabels"
)

// A producer checks the samples its instrumentation emits in a test, against
// the reference specs or its own.
func Example() {
	samples := []metriclabels.Sample{
		{Family: "email_reply_compare_total", Labels: map[string]string{"result": "same"}},
		{Family: "email_reply_compare_total", Labels: map[string]string{"result": "behind"}},
		{Family: "capture_age_open_seconds_bucket", Labels: map[string]string{"source": "todoist", "le": "+Inf"}},
		// An identifier as a label, and a value outside the allowlist.
		{Family: "email_reply_compare_total", Labels: map[string]string{"result": "same", "thread_id": "t-42"}},
		{Family: "email_reply_compare_total", Labels: map[string]string{"result": "bounced"}},
	}
	r := metriclabels.Check(metriclabels.ReflectionSpecs(), samples)
	fmt.Print(r)
	fmt.Println("clean:", r.Clean())
	// Output:
	// family capture_age_open_seconds: emitted 1 of max 9 (declared 9, producers 1)
	// family email_reply_compare_total: emitted 2 of max 4 (declared 4, producers 1)
	// family mailbox_work_lookup_total: emitted 0 of max 16 (declared 16, producers 0)
	// forbidden_label family=email_reply_compare_total label=threadid (x1)
	// unexpected_value family=email_reply_compare_total label=result (x1)
	// clean: false
}
