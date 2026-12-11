package driver_test

import (
	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// layout names what the Run of the issue of the tests, 42, leaves in the
// checkout dir; with dir empty, the paths are relative to the checkout. The
// tests ask workspace for the paths: its own table pins them to their
// literal values.
func layout(dir string) workspace.Issue {
	return workspace.ForIssue(dir, 42)
}

// attemptOf is Attempt n of role in stage on ticket, in the Resume resume;
// n 0 is the Gate outside an Attempt.
func attemptOf(stage driver.Stage, role driver.Role, ticket, n, resume int) workspace.Attempt {
	return workspace.Attempt{Stage: string(stage), Role: string(role), Ticket: ticket, N: n, Resume: resume}
}

// implementation is Attempt n of the Implementer of a Direct Run of issue 42
// in the Resume resume.
func implementation(n, resume int) workspace.Attempt {
	return attemptOf(driver.StageImplementation, driver.RoleImplementer, 42, n, resume)
}

// prGate is the final Gate of the PR of issue 42 in the Resume resume.
func prGate(resume int) workspace.Attempt {
	return attemptOf(driver.StagePR, driver.RolePRWriter, 42, 0, resume)
}
