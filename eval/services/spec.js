// Service and manual-status eval: one scenario per answer the system's
// service manager can give (fakes.js speaks `systemctl is-active` as its
// manual page describes), and the two fixed statuses a manual monitor holds.
// "want" is what any monitor must conclude.
const C = [];
const add = (id, want, line) => C.push({ id, want, line });

add("service-active", "up", "IN SERVICE nginx");
add("service-active-suffix", "up", "IN SERVICE nginx.service");
add("service-template-instance", "up", "IN SERVICE getty@tty1");
add("service-inactive", "down", "IN SERVICE stopped");
add("service-failed", "down", "IN SERVICE crashed");
add("service-activating", "down", "IN SERVICE slow");
add("service-unknown", "down", "IN SERVICE nosuch");
add("manual-up", "up", "IN MANUAL status=up");
add("manual-down", "down", "IN MANUAL status=down");
module.exports = { C };
