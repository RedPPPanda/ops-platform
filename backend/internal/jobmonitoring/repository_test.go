package jobmonitoring

import "testing"

func TestRepositoryEmptyLookupsDoNotRequireDatabase(t *testing.T) {
	repository := NewRepository(nil)
	currents, err := repository.FindCurrents(1, nil)
	if err != nil || len(currents) != 0 {
		t.Fatalf("FindCurrents() = (%#v, %v)", currents, err)
	}
	historyTimes, err := repository.LatestHistorySampleTimes(1, nil)
	if err != nil || len(historyTimes) != 0 {
		t.Fatalf("LatestHistorySampleTimes() = (%#v, %v)", historyTimes, err)
	}
	nodeTimes, err := repository.LatestNodeHistorySampleTimes(1, nil)
	if err != nil || len(nodeTimes) != 0 {
		t.Fatalf("LatestNodeHistorySampleTimes() = (%#v, %v)", nodeTimes, err)
	}
}

func TestNodeSampleKeySeparatesJobAndNode(t *testing.T) {
	if NodeSampleKey("12", "node-3") == NodeSampleKey("1", "2node-3") {
		t.Fatal("expected composite sample keys to remain distinct")
	}
}
