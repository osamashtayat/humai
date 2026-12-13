package matchmaker

// Name is a constant, which is allowed.
const Name = "mm"

//archcheck:allow package-state: read-only table
var table = map[string]int{"a": 1}

//archcheck:allow package-state
var noReason = 1

//archcheck:allow init-func: nothing here needs it
var _ = table
