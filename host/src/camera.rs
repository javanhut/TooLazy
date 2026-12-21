use super::*;

// The exit code when the person, or the system, doesn't allow the camera.
const DENIED: i32 = 3;

// Local stdout pipe. No video is written to disk.
fn send(w: u32, h: u32, format: u32, data: &[u8]) -> Result<()> {
    let mut out = io::stdout().lock();
    for field in [w, h, format, data.len().try_into()?] {
        out.write_all(&field.to_le_bytes())?;
    }
    out.write_all(data)?;
    out.flush()?;
    Ok(())
}

#[cfg(target_os = "macos")]
pub fn capture(index: u32) -> Result<()> {
    use nokhwa::{pixel_format::RgbFormat, utils::*, Camera};
    let (tx, rx) = std::sync::mpsc::channel();
    nokhwa::nokhwa_initialize(move |allowed| {
        let _ = tx.send(allowed);
    });
    if !rx.recv()? {
        std::process::exit(DENIED);
    }
    // Closest only finds sizes the camera has exactly, so try the usual ones.
    let mut found = None;
    for (w, h) in [(640, 480), (1280, 720), (1920, 1080)] {
        let format = RequestedFormat::new::<RgbFormat>(RequestedFormatType::Closest(
            CameraFormat::new(Resolution::new(w, h), FrameFormat::YUYV, 30),
        ));
        if let Ok(cam) = Camera::new(CameraIndex::Index(index), format) {
            found = Some(cam);
            break;
        }
    }
    let mut cam = found.ok_or("No camera with a usable format")?;
    cam.open_stream()?;
    loop {
        let img = cam.frame()?.decode_image::<RgbFormat>()?;
        send(img.width(), img.height(), 0, img.as_raw())?;
    }
}

#[cfg(target_os = "linux")]
pub fn capture(index: u32) -> Result<()> {
    let path = format!("/dev/video{index}");
    if let Err(e) = std::fs::File::open(&path) {
        if e.kind() == io::ErrorKind::PermissionDenied {
            std::process::exit(DENIED);
        }
    }
    let mut cam =
        rscam::new(&path).map_err(|e| format!("Cannot open {path} via V4L2: {e}"))?;
    for &(w, h) in &[(640, 480), (1280, 720), (320, 240)] {
        for (fmt, code) in [(b"YUYV", 1), (b"MJPG", 2)] {
            for fps in [30, 15] {
                if cam
                    .start(&rscam::Config {
                        interval: (1, fps),
                        resolution: (w, h),
                        format: fmt,
                        ..Default::default()
                    })
                    .is_ok()
                {
                    loop {
                        let frame = cam.capture()?;
                        send(w, h, code, &frame)?;
                    }
                }
            }
        }
    }
    Err(format!("No compatible V4L2 YUYV or MJPEG stream on {path}").into())
}
