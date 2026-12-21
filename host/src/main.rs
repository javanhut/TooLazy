mod camera;
use std::io::{self, Read, Write};
type Result<T> = std::result::Result<T, Box<dyn std::error::Error>>;
#[cfg(target_os = "macos")]
mod darwin;
#[cfg(target_os = "linux")]
mod wayland;
#[cfg(target_os = "linux")]
mod x11;
#[derive(Clone)]
struct Patch {
    x: u32,
    y: u32,
    w: u32,
    h: u32,
    pixels: Vec<u8>,
}

fn serve(w: u32, h: u32, mut show: impl FnMut(Vec<Patch>) -> Result<()>) -> Result<()> {
    let mut out = io::stdout().lock();
    out.write_all(&w.to_le_bytes())?;
    out.write_all(&h.to_le_bytes())?;
    out.flush()?;
    let mut input = io::stdin().lock();
    loop {
        let mut frame = Vec::new();
        loop {
            let mut header = [0; 16];
            if let Err(e) = input.read_exact(&mut header) {
                if e.kind() == io::ErrorKind::UnexpectedEof {
                    return Ok(());
                }
                return Err(e.into());
            }
            let [x, y, tw, th] = std::array::from_fn(|i| {
                u32::from_le_bytes(header[4 * i..4 * i + 4].try_into().unwrap())
            });
            if header == [0; 16] {
                break;
            }
            if tw == 0
                || th == 0
                || tw > 256
                || th > 256
                || x > w.saturating_sub(tw)
                || y > h.saturating_sub(th)
                || tw > w
                || th > h
                || frame.len() >= 4096
            {
                return Err("invalid patch".into());
            }
            let mut pixels = vec![0; (tw * th * 4) as usize];
            input.read_exact(&mut pixels)?;
            #[cfg(target_os = "linux")]
            for px in pixels.chunks_exact_mut(4) {
                px.swap(0, 2);
            }
            frame.push(Patch {
                x,
                y,
                w: tw,
                h: th,
                pixels,
            });
        }
        show(frame)?;
        out.write_all(&[1])?;
        out.flush()?;
    }
}
#[cfg(target_os = "linux")]
fn main() -> Result<()> {
    if std::env::args().nth(1).as_deref() == Some("camera") {
        return camera::capture(
            std::env::args()
                .nth(2)
                .ok_or("missing camera index")?
                .parse()?,
        );
    }
    match std::env::args().nth(1).as_deref() {
        Some("pointer-wayland") => wayland::pointer_device(),
        Some("pointer-x11") => x11::pointer_device(),
        Some("wayland") => wayland::run(),
        Some("x11") => x11::run(),
        _ => Err("Expected x11 or wayland".into()),
    }
}
#[cfg(target_os = "macos")]
fn main() -> Result<()> {
    if std::env::args().nth(1).as_deref() == Some("camera") {
        return camera::capture(
            std::env::args()
                .nth(2)
                .ok_or("missing camera index")?
                .parse()?,
        );
    }
    darwin::run()
}

#[cfg(target_os = "linux")]
fn pointer(mut move_to: impl FnMut(u32, u32, u32, u32, bool) -> Result<()>) -> Result<()> {
    let mut input = io::stdin().lock();
    let mut out = io::stdout().lock();
    loop {
        out.write_all(&[1])?;
        out.flush()?;
        let mut buf = [0; 20];
        if let Err(e) = input.read_exact(&mut buf) {
            if e.kind() == io::ErrorKind::UnexpectedEof {
                return Ok(());
            }
            return Err(e.into());
        }
        let [x, y, w, h, click] =
            std::array::from_fn(|i| u32::from_le_bytes(buf[i * 4..i * 4 + 4].try_into().unwrap()));
        if x >= w || y >= h || click > 1 {
            return Err("invalid pointer event".into());
        }
        move_to(x, y, w, h, click == 1)?;
    }
}
