package api

import (
	"errors"
	"testing"
)

func TestCollectClusterDependenciesWithCheckersFindsExistingDependency(t *testing.T) {
	dependencies, err := collectClusterDependenciesWithCheckers(
		func(spec clusterDependencySpec) (bool, error) {
			return spec.table == "nodes", nil
		},
		func(spec clusterDependencySpec) (int64, error) {
			if spec.table != "nodes" {
				t.Fatalf("counter called for an unexpected table: %s", spec.table)
			}
			return 2, nil
		},
	)
	if err != nil {
		t.Fatalf("collect dependencies: %v", err)
	}
	if len(dependencies) != 1 || dependencies[0].Resource != "节点" || dependencies[0].Count != 2 {
		t.Fatalf("unexpected dependencies: %#v", dependencies)
	}
}

func TestCollectClusterDependenciesWithCheckersAllowsExistingTableWithoutDependency(t *testing.T) {
	dependencies, err := collectClusterDependenciesWithCheckers(
		func(spec clusterDependencySpec) (bool, error) {
			return spec.table == "nodes", nil
		},
		func(spec clusterDependencySpec) (int64, error) {
			if spec.table != "nodes" {
				t.Fatalf("counter called for an unexpected table: %s", spec.table)
			}
			return 0, nil
		},
	)
	if err != nil {
		t.Fatalf("collect dependencies: %v", err)
	}
	if len(dependencies) != 0 {
		t.Fatalf("expected no dependencies, got %#v", dependencies)
	}
}

func TestCollectClusterDependenciesWithCheckersSkipsMissingTables(t *testing.T) {
	counterCalled := false
	dependencies, err := collectClusterDependenciesWithCheckers(
		func(clusterDependencySpec) (bool, error) { return false, nil },
		func(clusterDependencySpec) (int64, error) {
			counterCalled = true
			return 0, nil
		},
	)
	if err != nil {
		t.Fatalf("collect dependencies: %v", err)
	}
	if counterCalled {
		t.Fatal("counter should not run for a missing table")
	}
	if len(dependencies) != 0 {
		t.Fatalf("expected no dependencies, got %#v", dependencies)
	}
}

func TestCollectClusterDependenciesWithCheckersPropagatesTableExistenceError(t *testing.T) {
	tableErr := errors.New("metadata query failed")
	counterCalled := false
	dependencies, err := collectClusterDependenciesWithCheckers(
		func(spec clusterDependencySpec) (bool, error) {
			if spec.table == "nodes" {
				return false, tableErr
			}
			return false, nil
		},
		func(clusterDependencySpec) (int64, error) {
			counterCalled = true
			return 0, nil
		},
	)
	if !errors.Is(err, tableErr) {
		t.Fatalf("expected table existence error, got %v", err)
	}
	if dependencies != nil {
		t.Fatalf("expected no dependency result on error, got %#v", dependencies)
	}
	if counterCalled {
		t.Fatal("counter should not run after a table existence error")
	}
}

func TestCollectClusterDependenciesWithCheckersPropagatesCountError(t *testing.T) {
	countErr := errors.New("count query failed")
	dependencies, err := collectClusterDependenciesWithCheckers(
		func(spec clusterDependencySpec) (bool, error) {
			return spec.table == "nodes", nil
		},
		func(spec clusterDependencySpec) (int64, error) {
			if spec.table == "nodes" {
				return 0, countErr
			}
			return 0, nil
		},
	)
	if !errors.Is(err, countErr) {
		t.Fatalf("expected count error, got %v", err)
	}
	if dependencies != nil {
		t.Fatalf("expected no dependency result on error, got %#v", dependencies)
	}
}

func TestAttemptClusterDeleteDoesNotDeleteAfterDependencyCheckError(t *testing.T) {
	dependencyErr := errors.New("dependency check failed")
	deleteCalled := false
	attempt := attemptClusterDelete(
		func() ([]ClusterDependency, error) {
			return nil, dependencyErr
		},
		func() error {
			deleteCalled = true
			return nil
		},
	)
	if !errors.Is(attempt.dependencyErr, dependencyErr) {
		t.Fatalf("expected dependency error, got %v", attempt.dependencyErr)
	}
	if deleteCalled {
		t.Fatal("cluster delete callback must not run after dependency check failure")
	}
}

func TestAttemptClusterDeleteDoesNotDeleteWhenDependenciesExist(t *testing.T) {
	deleteCalled := false
	attempt := attemptClusterDelete(
		func() ([]ClusterDependency, error) {
			return []ClusterDependency{{Resource: "节点", Count: 1}}, nil
		},
		func() error {
			deleteCalled = true
			return nil
		},
	)
	if len(attempt.dependencies) != 1 {
		t.Fatalf("expected dependency result, got %#v", attempt.dependencies)
	}
	if deleteCalled {
		t.Fatal("cluster delete callback must not run when dependencies exist")
	}
}

func TestAttemptClusterDeleteDeletesOnlyAfterSuccessfulEmptyCheck(t *testing.T) {
	deleteCalled := false
	attempt := attemptClusterDelete(
		func() ([]ClusterDependency, error) { return nil, nil },
		func() error {
			deleteCalled = true
			return nil
		},
	)
	if attempt.dependencyErr != nil || attempt.deleteErr != nil {
		t.Fatalf("unexpected delete attempt errors: %#v", attempt)
	}
	if !deleteCalled {
		t.Fatal("cluster delete callback should run after a successful empty check")
	}
}
