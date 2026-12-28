// SPDX-License-Identifier: MIT

package lookback

import "testing"

func TestChargeOf(t *testing.T) {
	for _, c := range []struct {
		names []string
		want  Charge
	}{
		{[]string{"Late payment fee"}, Fee},
		{[]string{"", "Bank", "Fees"}, Fee},
		{[]string{"OVERDRAFT-CHARGE"}, Fee},
		{[]string{"Comisión por pago tardío"}, Fee},
		{[]string{"Interest charge fee"}, Interest},
		{[]string{"Purchase APR 24%"}, Interest},
		{[]string{"Intereses de la tarjeta"}, Interest},
		{[]string{"", "Banco", "Interés"}, Interest},
		{[]string{"Interesante"}, NoCharge},
		{[]string{"Coffee shop"}, NoCharge},
		{[]string{"Pinterest"}, NoCharge},
		{nil, NoCharge},
	} {
		if got := ChargeOf(c.names...); got != c.want {
			t.Errorf("%q: %d, want %d", c.names, got, c.want)
		}
	}
}
