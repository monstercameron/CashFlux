// SPDX-License-Identifier: MIT

// Package amountmath says what the text of an amount means:
//
//   - Read reads an amount the way people and banks write it.
//   - EvalAmount works out arithmetic in an amount field, such as 45.99*3.
//   - ParseSigned puts an amount and its direction together. Every form pairs an amount with a
//     control for money in or out, and a typed minus wins.
package amountmath

import (
	"math/big"
	"strings"

	"github.com/monstercameron/CashFlux/internal/money"
)

// EvalAmount works out an amount that is written as a calculation, such as "45.99*3" or "(12+8)*2".
// The arithmetic is exact and the result is rounded once, half away from zero, to the decimals of
// its currency. Numbers are read as in Read, so 12,50*2 is 25.00.
//
// ok is false for a plain number, for anything that is not a calculation, and for a result below
// zero, because an amount field has no sign. The field then keeps what was typed.
func EvalAmount(s string, decimals int) (result string, ok bool) {
	c := calculation{rest: strings.TrimSpace(s), decimals: decimals}
	if len(c.rest) > money.MaxAmountLength || !strings.ContainsAny(strings.TrimLeft(c.rest, "+-"), "+-*/()") {
		return "", false
	}
	v := c.sum()
	if c.failed || c.rest != "" || v.Sign() < 0 {
		return "", false
	}
	v.Mul(v, new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimals)), nil)))
	// For v of zero or more, half away from zero is the floor of v + 1/2.
	v.Add(v, big.NewRat(1, 2))
	minor := new(big.Int).Quo(v.Num(), v.Denom())
	if !minor.IsInt64() {
		return "", false
	}
	text, err := money.FormatMinorChecked(minor.Int64(), decimals)
	return text, err == nil
}

// calculation reads a sum of products of numbers and parentheses from left to right.
type calculation struct {
	rest     string
	decimals int
	failed   bool
}

func (c *calculation) next(operators string) byte {
	c.rest = strings.TrimSpace(c.rest)
	if c.rest == "" || !strings.Contains(operators, c.rest[:1]) {
		return 0
	}
	operator := c.rest[0]
	c.rest = c.rest[1:]
	return operator
}

func (c *calculation) sum() *big.Rat {
	total := c.product()
	for {
		switch c.next("+-") {
		case '+':
			total.Add(total, c.product())
		case '-':
			total.Sub(total, c.product())
		default:
			return total
		}
	}
}

func (c *calculation) product() *big.Rat {
	total := c.factor()
	for {
		switch c.next("*/") {
		case '*':
			total.Mul(total, c.factor())
		case '/':
			by := c.factor()
			if by.Sign() == 0 {
				c.failed = true
				return total
			}
			total.Quo(total, by)
		default:
			return total
		}
	}
}

func (c *calculation) factor() *big.Rat {
	switch c.next("+-(") {
	case '-':
		v := c.factor()
		return v.Neg(v)
	case '+':
		return c.factor()
	case '(':
		v := c.sum()
		if c.next(")") == 0 {
			c.failed = true
		}
		return v
	}
	end := strings.IndexAny(c.rest, "+-*/()")
	if end < 0 {
		end = len(c.rest)
	}
	word := strings.TrimSpace(strings.Trim(strings.TrimSpace(c.rest[:end]), symbols))
	c.rest = c.rest[end:]
	plain, err := Plain(word, c.decimals, Separators{})
	v, ok := new(big.Rat).SetString(plain)
	if err != nil || !ok {
		c.failed = true
		return new(big.Rat)
	}
	return v
}
