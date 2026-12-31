# Ubuntu with what the app loads when it starts, and what its tests need:
# a screen that nobody sees, a session bus, and what loads the app's entry
# into the menu of Files. Used by `mise run test:linux`.
ARG UBUNTU=26.04
FROM ubuntu:${UBUNTU}
RUN apt-get update \
 && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
      libgtk-4-1 libwebkitgtk-6.0-4 adwaita-icon-theme fonts-dejavu-core ca-certificates \
      xvfb xauth dbus dbus-x11 python3-nautilus \
 && rm -rf /var/lib/apt/lists/*
