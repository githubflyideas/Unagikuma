// gRPC health, Docker container state and certificate-expiry eval. Stand-ins
// speak each service's public interface (fix.js). "want" is what any monitor
// must conclude. tier "extra" is for what only a stronger monitor decides.
const C = [];
const add = (id, want, line, tier = "core") => C.push({ id, want, line, tier });
const G = 7301, TLS_SOON = 7311, TLS_LONG = 7312, CLOSED = 7399, SOCK = "/tmp/eval-extra-docker.sock";
add("grpc-serving", "up", `IN GRPC 127.0.0.1:${G}`);
add("grpc-service-serving", "up", `IN GRPC 127.0.0.1:${G} service=healthy`);
add("grpc-not-serving", "down", `IN GRPC 127.0.0.1:${G} service=off`);
add("grpc-unknown-service", "down", `IN GRPC 127.0.0.1:${G} service=nosuch`);
add("grpc-closed", "down", `IN GRPC 127.0.0.1:${CLOSED}`);
add("docker-running", "up", `IN DOCKER web socket=${SOCK}`);
add("docker-healthy", "up", `IN DOCKER healthy socket=${SOCK}`);
add("docker-unhealthy", "down", `IN DOCKER sick socket=${SOCK}`);
add("docker-stopped", "down", `IN DOCKER stopped socket=${SOCK}`);
add("docker-restarting", "down", `IN DOCKER looping socket=${SOCK}`, "extra");
add("docker-missing", "down", `IN DOCKER ghost socket=${SOCK}`);
add("cert-long-left", "up", `IN HTTP https://127.0.0.1:${TLS_LONG}/ cert-days=14`);
add("cert-no-threshold", "up", `IN HTTP https://127.0.0.1:${TLS_SOON}/`);
add("cert-expiring-soon", "down", `IN HTTP https://127.0.0.1:${TLS_SOON}/ cert-days=14`, "extra");
add("cert-critical-soon", "down", `IN HTTP https://127.0.0.1:${TLS_SOON}/ cert-critical-days=7`);
module.exports = { C, G, TLS_SOON, TLS_LONG, SOCK };
