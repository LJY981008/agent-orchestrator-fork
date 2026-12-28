package ladopriority

// niceFromGetpriority converts the raw getpriority value: Linux's system call
// returns 20 - nice so that it is never negative.
func niceFromGetpriority(raw int) int { return 20 - raw }
