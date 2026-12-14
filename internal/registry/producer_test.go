package registry

import "testing"

// TestProducerPositionStripsOnlyTheHandPrefix pins what the prefix means: it says
// who vouched for the name, not where the construction is. A caller that strips it
// anywhere else would read a hand-resolved producer as a file called
// "hand:metrics.go", which no change touches.
func TestProducerPositionStripsOnlyTheHandPrefix(t *testing.T) {
	tests := []struct {
		producer string
		position string
		hand     bool
	}{
		{producer: "metrics/operations.go:45", position: "metrics/operations.go:45"},
		{producer: "hand:metrics/operations.go:45", position: "metrics/operations.go:45", hand: true},
		// The schema refuses both of these; the helper still strips only the
		// prefix and invents nothing, so a defect reported by the schema reads the
		// same here as it would in a file.
		{producer: "hand:", position: "", hand: true},
		{producer: "", position: ""},
	}
	for _, test := range tests {
		if got := ProducerPosition(test.producer); got != test.position {
			t.Fatalf("ProducerPosition(%q) = %q, want %q", test.producer, got, test.position)
		}
		if got := IsHandProducer(test.producer); got != test.hand {
			t.Fatalf("IsHandProducer(%q) = %t, want %t", test.producer, got, test.hand)
		}
	}
}
