# The images a stack runs, built at once by scripts/build-images. The script
# passes every variable through the environment; none has a default, so that
# no version is written twice.
variable "IMAGE_TAG" {}
variable "GO_VERSION" {}
variable "NODE_VERSION" {}
variable "PNPM_VERSION" {}
variable "CADDY_TAG" {}

group "default" {
  targets = ["backend", "fakeidp", "frontend"]
}

# Caddy's image is tagged by its Dockerfile's contents, not the commit, so
# that a deploy replaces Caddy, dropping every connection, only when Caddy
# itself changed. scripts/build-images builds it only when its tag is not
# already on the machine.
group "caddy" {
  targets = ["caddy"]
}

# The context is the folder bake runs in: the script runs it from the
# repository root. type=docker loads each image into Docker's own store,
# whichever builder is in use.
target "backend" {
  context    = "."
  dockerfile = "deploy/Dockerfile.backend"
  args       = { GO_VERSION = GO_VERSION }
  tags       = ["nommie-backend:${IMAGE_TAG}"]
  output     = ["type=docker"]
}

target "fakeidp" {
  context    = "."
  dockerfile = "deploy/Dockerfile.fakeidp"
  args       = { GO_VERSION = GO_VERSION }
  tags       = ["nommie-fakeidp:${IMAGE_TAG}"]
  output     = ["type=docker"]
}

target "frontend" {
  context    = "."
  dockerfile = "deploy/Dockerfile.frontend"
  args       = { NODE_VERSION = NODE_VERSION, PNPM_VERSION = PNPM_VERSION }
  tags       = ["nommie-frontend:${IMAGE_TAG}"]
  output     = ["type=docker"]
}

target "caddy" {
  context    = "."
  dockerfile = "deploy/Dockerfile.caddy"
  tags       = ["nommie-caddy:${CADDY_TAG}"]
  output     = ["type=docker"]
}
