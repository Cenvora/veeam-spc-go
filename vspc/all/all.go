// Package all links in every generated API version so veeamspc.Typed can route
// to any of them. It is large; import single versions to keep builds small.
package all

import (
	_ "github.com/Cenvora/veeam-spc-go/vspc/v3_5_1"
	_ "github.com/Cenvora/veeam-spc-go/vspc/v3_6"
	_ "github.com/Cenvora/veeam-spc-go/vspc/v3_6_1"
	_ "github.com/Cenvora/veeam-spc-go/vspc/v3_6_2"
	_ "github.com/Cenvora/veeam-spc-go/vspc/v3_7"
)
