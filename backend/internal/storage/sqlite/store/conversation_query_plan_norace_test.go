//go:build !race

package store_test

import "time"

// conversationSnapshotBudget is how long the long-conversation read may take.
const conversationSnapshotBudget = 5 * time.Second
