// Push-monitor eval: a job calls a URL when it runs; the monitor is up while
// the calls keep coming, and down when one reports failure or none arrives in
// time. Each scenario is a list of calls (seconds after start; "up", "down"
// or "stray" for a call with a token that belongs to nobody) and the moment
// the monitor is read. The period is 6 s and the grace 2 s.
const C = [
  { id: "push-up", want: "up", calls: [[1, "up"]], at: 4 },
  { id: "push-reports-down", want: "down", calls: [[1, "down"]], at: 4 },
  { id: "push-never-sent", want: "down", calls: [], at: 15 },
  { id: "push-goes-late", want: "down", calls: [[1, "up"]], at: 15 },
  { id: "push-recovers", want: "up", calls: [[1, "down"], [3, "up"]], at: 6 },
  { id: "push-steady", want: "up", calls: [[1, "up"], [4, "up"], [7, "up"], [10, "up"], [13, "up"]], at: 15 },
  { id: "push-wrong-token", want: "down", calls: [[1, "stray"], [4, "stray"], [7, "stray"]], at: 15 },
];
const PERIOD = 6, GRACE = 2;
module.exports = { C, PERIOD, GRACE };
