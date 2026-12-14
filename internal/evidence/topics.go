package evidence

import (
	"fmt"
	"strings"
)

// topicsAdapter reads a Kafka topic listing: what an operator gets from
// `kafka-topics.sh --describe` or from a broker's admin API export.
//
// It proves that a topic exists and how many partitions it has. It proves nothing
// about the events in it — a topic with no messages still exists — so it never
// touches a series count, and it does not decide whether the topic carries facts
// or current state, because a compacted topic is a snapshot and paul cannot tell
// from a listing which one it is looking at.
type topicsAdapter struct{}

// topicsStores is the one store a topic listing describes.
var topicsStores = []string{"kafka"}

func (topicsAdapter) Name() string     { return "topics" }
func (topicsAdapter) Stores() []string { return topicsStores }

// topicsDump is the documented input shape (.paul/schema/evidence.topics.schema.json).
type topicsDump struct {
	Store  string        `json:"store"`
	AsOf   string        `json:"as_of"`
	Topics []topicsEntry `json:"topics"`
}

type topicsEntry struct {
	Name       string `json:"name"`
	Partitions *int   `json:"partitions"`
}

// Read parses one topic listing. store is the store the operator named, or empty
// when they named the adapter.
func (topicsAdapter) Read(path, store string) (Reading, error) {
	var dump topicsDump
	data, err := readJSON(path, ".paul/schema/evidence.topics.schema.json", &dump)
	if err != nil {
		return Reading{}, err
	}
	store, err = dumpStore(path, store, dump.Store, "kafka", topicsStores)
	if err != nil {
		return Reading{}, err
	}
	if len(dump.Topics) == 0 {
		return Reading{}, fmt.Errorf("%s: the listing names no topics: an empty listing proves nothing, so export the topic list, or do not pass this store's evidence", path)
	}

	objects := make([]Object, 0, len(dump.Topics))
	seen := map[string]int{}
	for i, topic := range dump.Topics {
		name := strings.TrimSpace(topic.Name)
		if name == "" {
			return Reading{}, fmt.Errorf("%s: topics[%d] has no name: name every topic as {\"name\":\"order-events\",\"partitions\":12}, because the name is the locator a row points at and a topic has no schema prefix", path, i)
		}
		if first, ok := seen[name]; ok {
			return Reading{}, fmt.Errorf("%s: topics[%d] repeats %s from topics[%d]: list each topic once", path, i, name, first)
		}
		seen[name] = i
		if topic.Partitions == nil {
			return Reading{}, fmt.Errorf("%s: topics[%d] (%s) has no partitions: write how many partitions the topic has (kafka-topics.sh --describe prints it), because a listing without it is a name an operator typed rather than a store paul read", path, i, name)
		}
		if *topic.Partitions < 1 {
			return Reading{}, fmt.Errorf("%s: topics[%d] (%s) reports %d partitions, want at least 1: a topic with none carries no events", path, i, name, *topic.Partitions)
		}
		objects = append(objects, Object{Key: name})
	}
	return Reading{Store: store, Path: path, Artefact: data, AsOf: dump.AsOf, Objects: objects}, nil
}

func init() { Register(topicsAdapter{}) }
