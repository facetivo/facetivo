package compiler

func groupCompatible(value expression, groups map[string]bool) bool {
	if groups[value.plan.Identity()] {
		return true
	}
	if value.row {
		return false
	}
	for _, child := range value.children {
		if !groupCompatible(child, groups) {
			return false
		}
	}
	return true
}
