package controllers

import "github.com/saraganabavank/sentinel/internal/resource"

func conditionStatusFor(phase resource.Phase) resource.ConditionStatus {
	if phase == resource.PhaseReady {
		return resource.ConditionTrue
	}
	return resource.ConditionFalse
}

func lastConditionReason(conditions []resource.Condition) string {
	if len(conditions) == 0 {
		return ""
	}
	return conditions[len(conditions)-1].Reason
}

// statusUnchanged reports whether phase/reason already match the object's
// current status. Controllers must skip the etcd write in that case: a
// status Put re-fires the same watch the controller is reading from, so an
// unconditional write on every reconcile would loop forever.
func statusUnchanged(status resource.Status, phase resource.Phase, reason string) bool {
	return status.Phase == phase && lastConditionReason(status.Conditions) == reason
}
