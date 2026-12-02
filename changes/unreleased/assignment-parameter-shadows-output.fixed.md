- A parameter or attribute declared in a block of a calculation's body, an assignment's
  body included, no longer overwrites an output of the calculation that has the same name:
  `assign w := 1 { in p : Integer default 5; }` in a calculation declaring `out p` wrote 5
  into that output.
