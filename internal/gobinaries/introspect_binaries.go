package gobinaries

import (
	"fmt"
	"sync"
)

type IntrospectionResult struct {
	Name   string
	Binary GoBinary
	Error  error
}

// IntrospectBinaries introspects every binary concurrently. The number of
// concurrent go commands is limited by the introspecter's command runner.
func IntrospectBinaries(introspecter *Introspecter, binaryNames []string) []IntrospectionResult {
	results := make([]IntrospectionResult, len(binaryNames))

	var wg sync.WaitGroup
	for i, binaryName := range binaryNames {
		wg.Go(func() {
			binary, err := introspecter.Introspect(binaryName)
			if err != nil {
				err = fmt.Errorf("could not introspect binary %s: %w", binaryName, err)
			}

			results[i] = IntrospectionResult{
				Name:   binaryName,
				Binary: binary,
				Error:  err,
			}
		})
	}
	wg.Wait()

	return results
}
