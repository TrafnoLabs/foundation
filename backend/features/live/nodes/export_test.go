package livenodes

// SetQueryWall makes a query graph run out of time after ms, for a test.
func SetQueryWall(ms int) { queryLimits.MaxWallMs = ms }
