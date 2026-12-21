// The external UI host owns the main loop and provides a borderless bitmap window.
// It copies a patch before returning. Keep the library loaded until process exit.
use super::*;
use libloading::Library;
pub fn run() -> Result<()> {
    let args: Vec<_> = std::env::args().skip(1).collect();
    if args.len() != 7 {
        return Err("expected host path, x, y, width, height, scale and level".into());
    }
    let [x, y, w, h, s] = std::array::from_fn(|i| args[i + 1].parse::<f64>().unwrap_or(0.));
    let level = args[6].parse::<i32>()?;
    if !(w > 0. && h > 0. && s > 0. && w * s <= 32768. && h * s <= 32768.) {
        return Err("bad output dimensions".into());
    }
    unsafe {
        let lib = Library::new(&args[0])?;
        let prepare = *lib.get::<extern "C" fn()>(b"tl_prepare")?;
        let run = *lib.get::<extern "C" fn()>(b"tl_run")?;
        let open = *lib.get::<extern "C" fn(f64, f64, f64, f64, i32) -> usize>(b"host_window")?;
        let write =
            *lib.get::<extern "C" fn(usize, i32, i32, i32, i32, f64, *const u8)>(b"host_pixels")?;
        let close = *lib.get::<extern "C" fn(usize)>(b"host_close")?;
        prepare();
        let panel = open(x, y, w, h, level);
        if panel == 0 {
            return Err("no overlay window".into());
        }
        std::thread::spawn(move || {
            let status = serve((w * s).ceil() as u32, (h * s).ceil() as u32, |patches| {
                for p in patches {
                    let data = if p.pixels.iter().all(|v| *v == 0) {
                        std::ptr::null()
                    } else {
                        p.pixels.as_ptr()
                    };
                    write(
                        panel, p.x as i32, p.y as i32, p.w as i32, p.h as i32, s, data,
                    )
                }
                Ok(())
            });
            close(panel);
            std::process::exit(if status.is_ok() { 0 } else { 1 })
        });
        run();
    }
    Ok(())
}
