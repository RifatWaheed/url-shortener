FROM golang:1.27-alpine AS build
WORKDIR /app
COPY go.mod ./
COPY go.sum ./
RUN go mod download
COPY . .
# Declared this late on purpose: it changes every commit, and would otherwise
# invalidate the cached module download above.
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /bin/snip .
# =================================================== #

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /bin/snip /bin/snip
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/bin/snip"]
