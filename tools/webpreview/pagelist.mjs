// SPDX-License-Identifier: MIT
//
// Reads the page addresses somebody types for a check, separated by spaces: "/accounts /todo", or
// "accounts todo".

// Git Bash on Windows makes a path of its own folder out of an address: /accounts arrives as
// C:/Program Files/Git/accounts, with a space in it.
const madeAPath = /[A-Za-z]:\/(?:[^:]*?\/)?Git(?=\/)/g;

export const pagesFrom = (text) =>
  text.replace(madeAPath, "").split(/\s+/).filter(Boolean).map((word) => {
    if (/[\\:]/.test(word) || word.startsWith("-")) {
      throw new Error(`"${word}" is not the address of a page. Write addresses such as "accounts todo", with spaces between them.`);
    }
    return word.startsWith("/") ? word : `/${word}`;
  });
