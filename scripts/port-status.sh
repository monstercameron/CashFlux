#!/usr/bin/env bash
# SPDX-License-Identifier: MIT
#
# Prints the state of the GoWebFrameWerks port from its GitHub issues.
# Completed = closed as completed; in testing = open with "port:testing";
# in progress = open with "port:in-progress". The tracker (#295) is not counted.
# A defect labelled "port:fixed" is fixed on the port branch and closes when that is released.
set -euo pipefail

repo="${1:-monstercameron/CashFlux}"
gh issue list -R "$repo" --label port --state all -L 1000 \
  --json number,title,state,stateReason,labels --jq '
  def has($n): any(.labels[]; .name == $n);
  map(select(.number != 295)) as $all
  | def row($name; $set):
      "\($name): total \($set|length), in progress \([$set[]|select(.state=="OPEN" and has("port:in-progress"))]|length), in testing \([$set[]|select(.state=="OPEN" and has("port:testing"))]|length), completed \([$set[]|select(.state=="CLOSED" and .stateReason!="NOT_PLANNED")]|length)";
  row("All"; $all),
  (("baseline","kernel","verify","ui","mobile","performance") as $d
    | row("  " + $d; [$all[]|select(has("port:" + $d))]))'
gh issue list -R "$repo" --label defect --state all -L 1000 --json state,labels --jq '
  "Defects found: \(length), fixed \([.[] | select(.state == "CLOSED" or any(.labels[]; .name == "port:fixed"))] | length)"'
