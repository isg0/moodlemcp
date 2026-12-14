// Copyright 2026 Alexander Butenschön
// SPDX-License-Identifier: Apache-2.0

package confirmtest_test

import (
	"testing"

	"github.com/isg0/moodlemcp/tools"
	"github.com/isg0/moodlemcp/tools/confirmtest"
)

func TestMemoryConfirmStoreConforms(t *testing.T) {
	t.Parallel()
	confirmtest.Run(t, func(*testing.T) tools.ConfirmStore { return tools.NewMemoryConfirmStore() })
}
