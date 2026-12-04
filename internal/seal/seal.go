// SPDX-License-Identifier: MIT

// Package seal keeps schemycro.Dialect from being implemented outside this module: its method
// Sealed takes a Token, which no other module can name.
package seal

// Token is the argument of schemycro.Dialect's method Sealed.
type Token struct{}
