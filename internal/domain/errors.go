package domain

import (
	"errors"
	"fmt"
)

var (
	ErrNotFound        = errors.New("resource not found")
	ErrValidation      = errors.New("validation error")
	ErrInfeasible      = errors.New("seating plan is infeasible")
	ErrVersionConflict = errors.New("plan version conflict")
	ErrAlreadyExists   = errors.New("resource already exists")
)

// ValidationError provides field-level details for HTTP 400 responses.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	if e.Field != "" {
		return fmt.Sprintf("%s: %s", e.Field, e.Message)
	}
	return e.Message
}

func (e *ValidationError) Unwrap() error {
	return ErrValidation
}

// VersionConflictError signals optimistic concurrency failure on SeatingPlan.Version.
type VersionConflictError struct {
	PlanID          string
	ExpectedVersion int
	CurrentVersion  int
}

func (e *VersionConflictError) Error() string {
	return fmt.Sprintf("plan %q version conflict: expected %d, current is %d",
		e.PlanID, e.ExpectedVersion, e.CurrentVersion)
}

func (e *VersionConflictError) Unwrap() error {
	return ErrVersionConflict
}

// InfeasibleError signals that hard constraints cannot all be satisfied simultaneously.
type InfeasibleError struct {
	Report ValidationReport
}

func (e *InfeasibleError) Error() string {
	if len(e.Report.Errors) > 0 {
		return e.Report.Errors[0].Message
	}
	return ErrInfeasible.Error()
}

func (e *InfeasibleError) Unwrap() error {
	return ErrInfeasible
}
