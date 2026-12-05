{
  description = "ggwd: the window system of ggui";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";

  outputs =
    { nixpkgs, ... }:
    let
      inherit (nixpkgs) lib;

      forAllSystems =
        f:
        lib.genAttrs [
          "x86_64-linux"
          "aarch64-linux"
          "aarch64-darwin"
        ] (system: f nixpkgs.legacyPackages.${system});

      # ggwd is Go without cgo: what it needs of the system it opens at run
      # time through purego, by name. Nix has no global library path for
      # those names to resolve in, so the Linux ones are listed here.
      runtimeLibraries =
        pkgs:
        lib.optionals pkgs.stdenv.hostPlatform.isLinux (
          with pkgs;
          [
            # Drawing: libglvnd's libGL, libOpenGL, libGLESv2 and libEGL,
            # and Vulkan for ggfx's native renderer.
            libGL
            vulkan-loader
            # Wayland windows.
            wayland
            libxkbcommon
            # X11 windows.
            libx11
            libxcursor
            libxext
            libxi
            libxinerama
            libxrandr
            libxrender
          ]
        );
    in
    {
      # ggwd is a library, so there is no package: the shell is the flake.
      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShell {
          packages =
            with pkgs;
            [
              # The version go.mod names.
              go_1_27
              gopls
            ]
            ++ lib.optionals stdenv.hostPlatform.isLinux [
              # An X server and a window manager for the tests that open
              # windows, as CI runs them (.github/workflows/test.yml):
              # xvfb-run -a sh -c 'openbox & go test ./...'
              xvfb-run
              openbox
            ]
            # Their headers, for the tests that check the Go mirrors of the
            # C structs with cgo (-tags ggwdwlcheck,ggwdxlibcheck).
            ++ runtimeLibraries pkgs;

          # The binaries go builds have no run path, so the shell lends them
          # the libraries.
          LD_LIBRARY_PATH = lib.makeLibraryPath (runtimeLibraries pkgs);
        };
      });

      formatter = forAllSystems (pkgs: pkgs.nixfmt);
    };
}
