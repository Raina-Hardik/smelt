# smelt is a process ORCHESTRATOR, not a self-contained binary: it shells out to
# ffmpeg/ffprobe, and for --keep-dynamic-hdr to dovi_tool, hdr10plus_tool and
# mkvmerge.
# A `scratch` base has none of those, so the image could run `smelt version` but
# every real transcode died with "ffmpeg not found on PATH". Base on Alpine and
# install ffmpeg (ffprobe ships in the same package) so the image actually works.
#
# Notes:
#   - The CGO-disabled static binary runs fine against musl.
#   - Alpine's ffmpeg lacks non-free encoders (e.g. libfdk_aac). Acceptable for
#     a general-purpose image.
#   - The Intel drivers make VAAPI and Quick Sync work once the host's /dev/dri
#     is passed through. They exist for x86_64 only.
FROM alpine:3.25

RUN apk add --no-cache ffmpeg tini mkvtoolnix dovi-tool hdr10plus-tool && \
    if [ "$(apk --print-arch)" = x86_64 ]; then \
        apk add --no-cache intel-media-driver onevpl-intel-gpu; \
    fi

# Receives the architecture argument from GitHub Actions (buildx resolves the
# matching Alpine layers per-arch automatically).
ARG TARGETARCH

# Copy the pre-compiled linux binary matching the architecture
COPY smelt-linux-${TARGETARCH} /usr/local/bin/smelt

# Documents `smelt serve`'s default port; has no effect unless the run command
# actually starts the server (`docker run ... smelt serve --addr 0.0.0.0:7700`).
EXPOSE 7700

# smelt would otherwise be PID 1 and inherit every process a cancelled run
# leaves behind without ever reaping it, so cancels waited out their full
# timeout and zombies piled up. tini reaps them.
ENTRYPOINT ["/sbin/tini", "--", "/usr/local/bin/smelt"]
