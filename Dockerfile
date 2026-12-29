# Offline operator image. Prepare the locked static binary with
# bash ci/prepare-operator.sh before invoking docker build.
FROM scratch
COPY --chown=65532:65532 --chmod=0555 bin/minka /minka
USER 65532:65532
ENTRYPOINT ["/minka"]
CMD ["help"]
