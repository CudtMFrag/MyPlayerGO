import os
import vapoursynth as vs

here = os.path.dirname(os.path.abspath(__file__))
core = vs.core
core.max_cache_size = 256
core.std.LoadPlugin(os.path.join(here, "vsvfx.dll"))
core.vsvfx.Interpolate(
    video_in,
    multi=int(user_data),
    worker=os.path.join(here, "vfg-worker.exe"),
    vfx_dir=os.path.join(os.path.dirname(here), "nvidia-vfx", "nvvfx", "libs"),
    fps=container_fps,
).set_output()
