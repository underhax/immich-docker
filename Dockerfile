FROM ghcr.io/immich-app/immich-server:v4.0.1@sha256:f77527b0defb6cb2a031913d654664096258383d80888cae77c15661b9593907 AS donor

FROM donor AS runtime-extractor

SHELL ["/bin/bash", "-o", "pipefail", "-c"]

RUN set -eu && \
    mkdir -p \
      /out/usr/bin \
      /out/usr/sbin \
      /out/usr/lib \
      /out/usr/local/bin \
      /out/usr/local/lib \
      /out/usr/share \
      /out/usr/src/app/upload \
      /out/build \
      /out/etc/ssl \
      /out/var/run/postgresql \
      /out/var/run/valkey \
      /out/mnt/media \
      /out/cache \
      /out/data \
      /out/tmp \
      /out/run && \
    ln -s usr/bin /out/bin && \
    ln -s usr/sbin /out/sbin && \
    ln -s usr/lib /out/lib && \
    if [ -d /lib64 ]; then \
      mkdir -p /out/usr/lib64 && \
      ln -s usr/lib64 /out/lib64; \
    fi && \
    LIBC_PATH="$(find /usr/lib -maxdepth 2 -name libc.so.6 | head -n1)" && \
    test -n "${LIBC_PATH}" && \
    MULTIARCH="$(basename "$(dirname "${LIBC_PATH}")")" && \
    mkdir -p "/out/usr/lib/${MULTIARCH}" && \
    cp -a /usr/src/app/server /out/usr/src/app/server && \
    rm -rf \
      /out/usr/src/app/server/bin \
      /out/usr/src/app/server/pnpm-lock.yaml \
      /out/usr/src/app/server/pnpm-workspace.yaml \
      /out/usr/src/app/server/dist/tsconfig.build.tsbuildinfo && \
    find /out/usr/src/app/server -type f \( -name '*.d.ts' -o -name '*.js.map' -o -name '*.d.ts.map' \) -delete && \
    find /out/usr/src/app/server -type f -name '*.node' \( -path '*darwin*' -o -path '*win32*' -o -name '*musl*' \) -delete && \
    case "${MULTIARCH}" in \
      x86_64-linux-gnu) \
        find /out/usr/src/app/server -type f -name '*.node' \( -path '*linux-arm64*' -o -path '*linux-arm/*' -o -name '*arm64*' \) -delete ;; \
      aarch64-linux-gnu) \
        find /out/usr/src/app/server -type f -name '*.node' \( -path '*linux-x64*' -o -path '*linux-arm/*' -o -name '*x64*' \) -delete ;; \
    esac && \
    EXIFTOOL_BIN="$(find /out/usr/src/app/server/node_modules/.pnpm -path '*/exiftool-vendored.pl/bin/exiftool' -type f | head -n1)" && \
    test -n "${EXIFTOOL_BIN}" && \
    sed -i '1s|^#!/usr/bin/env perl$|#!/usr/bin/perl|' "${EXIFTOOL_BIN}" && \
    rm -f "$(dirname "${EXIFTOOL_BIN}")/build_geolocation" && \
    cp -a /build/build-lock.json /out/build/build-lock.json && \
    cp -a /build/geodata /out/build/geodata && \
    cp -a /build/www /out/build/www && \
    cp -a /build/plugins /out/build/plugins && \
    NODE_VER="${NODE_VERSION:-$(/usr/local/bin/node --version)}" && \
    printf '%s\n' "${NODE_VER#v}" > /out/build/node-version && \
    cp -L /usr/local/bin/node /out/usr/local/bin/node && \
    ln -s /usr/local/bin/node /out/usr/local/bin/nodejs && \
    mkdir -p /out/usr/lib/jellyfin-ffmpeg && \
    cp -L /usr/lib/jellyfin-ffmpeg/ffmpeg /out/usr/lib/jellyfin-ffmpeg/ffmpeg && \
    cp -L /usr/lib/jellyfin-ffmpeg/ffprobe /out/usr/lib/jellyfin-ffmpeg/ffprobe && \
    ln -s /usr/lib/jellyfin-ffmpeg/ffmpeg /out/usr/bin/ffmpeg && \
    ln -s /usr/lib/jellyfin-ffmpeg/ffprobe /out/usr/bin/ffprobe && \
    cp -L /usr/bin/perl /out/usr/bin/perl && \
    for d in \
      "/usr/lib/${MULTIARCH}/perl-base" \
      "/usr/lib/${MULTIARCH}/perl" \
      "/usr/lib/${MULTIARCH}/perl5" \
      /usr/share/perl \
      /usr/share/perl5; do \
      if [ -d "${d}" ]; then \
        mkdir -p "/out$(dirname "${d}")" && \
        cp -a "${d}" "/out${d}"; \
      fi; \
    done && \
    for pg_dir in /usr/lib/postgresql/*; do \
      if [ -d "${pg_dir}/bin" ]; then \
        mkdir -p "/out${pg_dir}/bin"; \
        for tool in pg_dump pg_dumpall psql; do \
          if [ -e "${pg_dir}/bin/${tool}" ]; then \
            cp -L "${pg_dir}/bin/${tool}" "/out${pg_dir}/bin/${tool}"; \
          fi; \
        done; \
      fi; \
    done && \
    if [ -e /usr/bin/pigz ]; then \
      cp -L /usr/bin/pigz /out/usr/bin/pigz; \
    fi && \
    cp -L /usr/bin/gzip /out/usr/bin/gzip && \
    for vips_mod in /usr/local/lib/vips-modules-*; do \
      if [ -d "${vips_mod}" ]; then \
        cp -a "${vips_mod}" "/out${vips_mod}"; \
      fi; \
    done && \
    for im_dir in /usr/local/lib/ImageMagick-*; do \
      if [ -d "${im_dir}" ]; then \
        cp -a "${im_dir}" "/out${im_dir}"; \
      fi; \
    done && \
    rm -rf /out/usr/local/lib/ImageMagick-*/modules-*/filters && \
    for coder in msl mvg url pdf ps ps2 ps3 xps ept video html label caption txt inline svg pango dot stegano debug info x xwd; do \
      rm -f \
        /out/usr/local/lib/ImageMagick-*/modules-*/coders/"${coder}.so" \
        /out/usr/local/lib/ImageMagick-*/modules-*/coders/"${coder}.la"; \
    done && \
    if [ -d /etc/ImageMagick ]; then \
      cp -a /etc/ImageMagick /out/etc/ImageMagick; \
    fi && \
    if [ -f /out/etc/ImageMagick/policy.xml ]; then \
      for coder in MSVG SVG PDF PS PS2 PS3 EPS EPT XPS SHOW WIN PLT CAPTION PANGO HTML VIDEO INLINE DOT; do \
        sed -i "/pattern=[\"']${coder}[\"']/d" /out/etc/ImageMagick/policy.xml; \
        sed -i -e '/<\/policymap>/i\  <policy domain="coder" rights="none" pattern="'"${coder}"'"/>' \
               -e '/<\/policymap>/i\  <policy domain="module" rights="none" pattern="'"${coder}"'"/>' \
               /out/etc/ImageMagick/policy.xml; \
      done; \
    fi && \
    if [ -d "/usr/lib/${MULTIARCH}/gdk-pixbuf-2.0" ]; then \
      cp -a "/usr/lib/${MULTIARCH}/gdk-pixbuf-2.0" "/out/usr/lib/${MULTIARCH}/gdk-pixbuf-2.0" && \
      rm -f "/out/usr/lib/${MULTIARCH}/gdk-pixbuf-2.0/gdk-pixbuf-query-loaders"; \
    fi && \
    if [ -d "/usr/lib/${MULTIARCH}/gconv" ]; then \
      cp -a "/usr/lib/${MULTIARCH}/gconv" "/out/usr/lib/${MULTIARCH}/gconv"; \
    fi && \
    for opt in /etc/fonts /usr/share/fontconfig /etc/ld.so.conf /etc/ld.so.conf.d /etc/nsswitch.conf /etc/ssl/openssl.cnf /etc/mime.types /etc/services /etc/protocols; do \
      if [ -e "${opt}" ]; then \
        mkdir -p "/out$(dirname "${opt}")" && \
        cp -a "${opt}" "/out${opt}"; \
      fi; \
    done && \
    find /out -type f \( -name '*.a' -o -name '*.o' \) -delete && \
    rm -f "/out/usr/lib/${MULTIARCH}"/perl/*/CORE/*.h && \
    norm_path() { \
      case "$1" in \
        /lib/*|/lib64/*) printf '/usr%s\n' "$1" ;; \
        *) printf '%s\n' "$1" ;; \
      esac; \
    } && \
    copy_lib() { \
      local src="$1"; \
      [ -e "${src}" ] || [ -L "${src}" ] || return 0; \
      case "${src}" in \
        /out/*) return 0 ;; \
      esac; \
      local norm; \
      norm="$(norm_path "${src}")"; \
      mkdir -p "/out$(dirname "${norm}")"; \
      cp -a "${src}" "/out${norm}"; \
      local real; \
      real="$(readlink -f "${src}" || true)"; \
      if [ -n "${real}" ] && [ -e "${real}" ]; then \
        local norm_real; \
        norm_real="$(norm_path "${real}")"; \
        if [ "${norm_real}" != "${norm}" ]; then \
          mkdir -p "/out$(dirname "${norm_real}")"; \
          cp -a "${real}" "/out${norm_real}"; \
        fi; \
      fi; \
    } && \
    for loader in /lib/ld-linux*.so* /lib64/ld-linux*.so* "/usr/lib/${MULTIARCH}"/ld-linux*.so*; do \
      copy_lib "${loader}"; \
    done && \
    for dlopen_lib in \
      "/usr/lib/${MULTIARCH}"/libmimalloc.so* \
      "/usr/lib/${MULTIARCH}"/libnss_files.so* \
      "/usr/lib/${MULTIARCH}"/libnss_dns.so* \
      "/usr/lib/${MULTIARCH}"/libnss_compat.so* \
      "/usr/lib/${MULTIARCH}"/libresolv.so* \
      "/usr/lib/${MULTIARCH}"/libgcc_s.so*; do \
      copy_lib "${dlopen_lib}"; \
    done && \
    BINARIES=( \
      /out/usr/local/bin/node \
      /out/usr/lib/jellyfin-ffmpeg/ffmpeg \
      /out/usr/lib/jellyfin-ffmpeg/ffprobe \
      /out/usr/bin/perl \
      /out/usr/bin/gzip \
    ) && \
    if [ -e /out/usr/bin/pigz ]; then \
      BINARIES+=(/out/usr/bin/pigz); \
    fi && \
    { \
      printf '%s\n' "${BINARIES[@]}"; \
      find /out/usr/lib/postgresql -type f -path '*/bin/*' 2>/dev/null || true; \
      find /out -type f \( -name '*.node' -o -name '*.so' -o -name '*.so.*' \) 2>/dev/null || true; \
    } | sort -u | while IFS= read -r elf; do \
      ldd "${elf}" 2>/dev/null || true; \
    done | awk '/=> \//{print $3} /^\t\//{print $1}' | sort -u | while IFS= read -r lib; do \
      copy_lib "${lib}"; \
    done && \
    ldconfig -r /out && \
    for elf in "${BINARIES[@]}"; do \
      ldd_out="$(ldd "${elf}" 2>&1 || true)"; \
      if printf '%s\n' "${ldd_out}" | grep -q 'not found'; then \
        printf 'Missing shared library for %s:\n%s\n' "${elf}" "${ldd_out}" >&2; \
        exit 1; \
      fi; \
      printf '%s\n' "${ldd_out}" | awk '/=> \//{print $3} /^\t\//{print $1}' | sort -u | while IFS= read -r lib; do \
        lib_norm="$(norm_path "${lib}")"; \
        test -e "/out${lib_norm}" || { printf 'Missing library in /out: %s\n' "${lib_norm}" >&2; exit 1; }; \
      done; \
    done && \
    chown -R 0:0 /out && \
    find /out -perm /6000 -type f -exec chmod a-s {} + && \
    find /out -type f ! -name '*.node' ! -name '*.so' ! -name '*.so.*' -exec chmod 0444 {} + && \
    find /out -type f \( -name '*.node' -o -name '*.so' -o -name '*.so.*' \) -exec chmod 0555 {} + && \
    chmod 0555 "${BINARIES[@]}" "${EXIFTOOL_BIN}" && \
    find /out/usr/lib/postgresql -type f -path '*/bin/*' -exec chmod 0555 {} + && \
    find /out -type d -exec chmod 0755 {} + && \
    chmod 1777 /out/tmp /out/run && \
    for bin in "${BINARIES[@]}" "${EXIFTOOL_BIN}"; do \
      test -x "${bin}"; \
    done && \
    test -f /out/build/build-lock.json && \
    test -s /out/build/node-version && \
    test -f /out/etc/ImageMagick/policy.xml && \
    test -f /out/etc/ld.so.cache && \
    test -f /out/usr/src/app/server/dist/main.js && \
    test -f "/out/usr/lib/${MULTIARCH}/libmimalloc.so.3"

FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine3.25@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS go-builder

ARG TARGETOS
ARG TARGETARCH

WORKDIR /build

COPY go.mod ./
COPY launcher/ ./launcher/

RUN mkdir -p /out/etc/ssl/certs /out/usr/lib/ssl && \
    chmod 0755 /out/etc /out/etc/ssl /out/etc/ssl/certs /out/usr /out/usr/lib /out/usr/lib/ssl && \
    cp /etc/ssl/certs/ca-certificates.crt /out/etc/ssl/certs/ca-certificates.crt && \
    chmod 0444 /out/etc/ssl/certs/ca-certificates.crt && \
    ln -s certs/ca-certificates.crt /out/etc/ssl/cert.pem && \
    ln -s /etc/ssl/certs/ca-certificates.crt /out/usr/lib/ssl/cert.pem && \
    ln -s /etc/ssl/certs /out/usr/lib/ssl/certs && \
    ln -s /etc/ssl/openssl.cnf /out/usr/lib/ssl/openssl.cnf && \
    CGO_ENABLED=0 GOOS="${TARGETOS}" GOARCH="${TARGETARCH}" go build -ldflags="-s -w" -trimpath -o /out/immich-launcher ./launcher

FROM scratch AS final

ENV PATH="/usr/local/bin:/usr/bin" \
    HOME="/tmp" \
    LC_ALL="C.UTF-8" \
    LANG="C.UTF-8" \
    NODE_ENV="production" \
    MAGICK_CONFIGURE_PATH="/etc/ImageMagick" \
    SSL_CERT_FILE="/etc/ssl/certs/ca-certificates.crt"

WORKDIR /usr/src/app

COPY --from=runtime-extractor /out/ /
COPY --from=go-builder /out/etc/ssl/certs /etc/ssl/certs
COPY --from=go-builder /out/etc/ssl/cert.pem /etc/ssl/cert.pem
COPY --from=go-builder /out/usr/lib/ssl /usr/lib/ssl
COPY --from=go-builder --chmod=0555 /out/immich-launcher /usr/local/bin/immich-launcher

EXPOSE 2283

ENTRYPOINT ["/usr/local/bin/immich-launcher"]
