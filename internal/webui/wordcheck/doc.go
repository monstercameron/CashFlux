// SPDX-License-Identifier: MIT

// Package wordcheck has only tests. They read the source of the app and compare every text that is said with values
// with the places the text has for them, in every language. "Enter the amount in %s." was said without the currency,
// and a refusal ended in "%!(EXTRA string=Joint Checking)"; a test of the code of a refusal sees neither.
package wordcheck
