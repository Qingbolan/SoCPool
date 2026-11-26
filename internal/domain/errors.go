package domain

import "errors"

var ErrConflict = errors.New("conflict")
var ErrCapacity = errors.New("queue_capacity")
var ErrNotFound = errors.New("not_found")
var ErrPolicyChanged = errors.New("run_policy_changed")
