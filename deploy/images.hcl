# The images a stack runs, built at once by scripts/build-images. The script
# passes every variable through the environment; none has a default, so that
# no version is written twice.
variable "IMAGE_TAG" {}
# The committer time of the checkout's commit, in seconds since 1970, which
# the backend's and the deployer's images carry: a deploy compares two
# images' times to find a rollback, with no git history at hand.
variable "COMMIT_TIME" {}
# Which earlier versions the schema serves (scripts/schema-record), and yes
# or no, whether that was found from the tags the checkout held. The same two
# images carry both.
variable "SERVES_FROM" {}
variable "TAGS_AS_HELD" {}
variable "PNPM_VERSION" {}
# The folder of compiled Go programs: backend/, deployer/ and fakeidp/, each with what
# its image holds and nothing else.
variable "GO_BINARIES" {}
variable "CADDY_TAG" {}
# Empty for local images; the registry prefix, ending in a slash, for the
# names a public environment runs. The fake provider is local alone.
variable "IMAGE_PREFIX" {}

# The context is the folder bake runs in: the script runs it from the
# repository root. type=docker loads each image into Docker's own store,
# whichever builder is in use.
target "backend" {
  context    = "."
  contexts   = { binaries = "${GO_BINARIES}/backend" }
  dockerfile = "deploy/Dockerfile.backend"
  args       = { COMMIT_TIME = COMMIT_TIME, SERVES_FROM = SERVES_FROM, TAGS_AS_HELD = TAGS_AS_HELD }
  tags       = ["${IMAGE_PREFIX}nommie-backend:${IMAGE_TAG}"]
  output     = ["type=docker"]
}

# The deployer: the commit's deploy/ folder and the program its scripts ask,
# which deploy the commit's own images. It knows them by the tag it was built
# with.
target "deployer" {
  context    = "."
  contexts   = { binaries = "${GO_BINARIES}/deployer" }
  dockerfile = "deploy/Dockerfile.deployer"
  args       = { COMMIT = IMAGE_TAG, COMMIT_TIME = COMMIT_TIME, SERVES_FROM = SERVES_FROM, TAGS_AS_HELD = TAGS_AS_HELD }
  tags       = ["${IMAGE_PREFIX}nommie-deployer:${IMAGE_TAG}"]
  output     = ["type=docker"]
}

target "fakeidp" {
  context    = "."
  contexts   = { binaries = "${GO_BINARIES}/fakeidp" }
  dockerfile = "deploy/Dockerfile.fakeidp"
  tags       = ["nommie-fakeidp:${IMAGE_TAG}"]
  output     = ["type=docker"]
}

target "frontend" {
  context    = "."
  dockerfile = "deploy/Dockerfile.frontend"
  args       = { PNPM_VERSION = PNPM_VERSION }
  tags       = ["${IMAGE_PREFIX}nommie-frontend:${IMAGE_TAG}"]
  output     = ["type=docker"]
}

# Caddy's image is tagged by its Dockerfile's contents, not the commit, so
# that a deploy replaces Caddy, dropping every connection, only when Caddy
# itself changed.
target "caddy" {
  context    = "."
  dockerfile = "deploy/Dockerfile.caddy"
  tags       = ["${IMAGE_PREFIX}nommie-caddy:${CADDY_TAG}"]
  output     = ["type=docker"]
}
