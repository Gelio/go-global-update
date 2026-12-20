package gocli

import (
	"errors"
	"strings"
)

func New(cmdRunner GoCmdRunner) GoCLI {
	return GoCLI{
		cmdRunner,
	}
}

type GoCLI struct {
	cmdRunner GoCmdRunner
}

func (cli *GoCLI) GetEnvVar(name string) (string, error) {
	return cli.cmdRunner.RunGoCommand("env", name)
}

// UpgradePackage installs the package at the given version. Callers pass the
// exact version they compared against, not "latest": the module's latest
// version may change in between (e.g. a retraction) and could downgrade it.
func (cli *GoCLI) UpgradePackage(name, version string, buildTags []string) (string, error) {
	if version == "" {
		// `go install pkg@` is never valid.
		return "", errors.New("cannot install " + name + " without a version")
	}

	args := []string{"install"}

	if len(buildTags) > 0 {
		args = append(args, "-tags", strings.Join(buildTags, ","))
	}

	args = append(args, name+"@"+version)

	return cli.cmdRunner.RunGoCommand(args...)
}
