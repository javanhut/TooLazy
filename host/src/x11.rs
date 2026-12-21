use super::*;
use x11rb::connection::RequestConnection;
use x11rb::{
    connection::Connection,
    protocol::{
        shape::{self, ConnectionExt as _},
        xproto::*,
    },
    wrapper::ConnectionExt as _,
    COPY_FROM_PARENT, NONE,
};

pub fn run() -> Result<()> {
    let (c, screen) = x11rb::connect(None)?;
    let root = &c.setup().roots[screen];
    let atom = |s: &str| -> Result<u32> { Ok(c.intern_atom(false, s.as_bytes())?.reply()?.atom) };
    if c.get_selection_owner(atom(&format!("_NET_WM_CM_S{screen}"))?)?
        .reply()?
        .owner
        == NONE
    {
        return Err("Transparent X11 windows need a compositing manager".into());
    }
    let visual = root
        .allowed_depths
        .iter()
        .filter(|d| d.depth == 32)
        .flat_map(|d| &d.visuals)
        .find(|v| {
            v.class == VisualClass::TRUE_COLOR
                && v.red_mask == 0xff0000
                && v.green_mask == 0xff00
                && v.blue_mask == 0xff
        })
        .ok_or("No ARGB visual")?;
    let (w, h) = (root.width_in_pixels, root.height_in_pixels);
    let win = c.generate_id()?;
    let cmap = c.generate_id()?;
    let gc = c.generate_id()?;
    let pixmap = c.generate_id()?;
    c.create_colormap(ColormapAlloc::NONE, cmap, root.root, visual.visual_id)?
        .check()?;
    c.create_pixmap(32, pixmap, root.root, w, h)?.check()?;
    c.create_gc(
        gc,
        pixmap,
        &CreateGCAux::new().foreground(0).graphics_exposures(0),
    )?;
    c.poly_fill_rectangle(
        pixmap,
        gc,
        &[Rectangle {
            x: 0,
            y: 0,
            width: w,
            height: h,
        }],
    )?;
    c.create_window(
        32,
        win,
        root.root,
        0,
        0,
        w,
        h,
        COPY_FROM_PARENT as u16,
        WindowClass::INPUT_OUTPUT,
        visual.visual_id,
        &CreateWindowAux::new()
            .background_pixmap(pixmap)
            .border_pixel(0)
            .override_redirect(1)
            .colormap(cmap),
    )?
    .check()?;
    c.shape_rectangles(
        shape::SO::SET,
        shape::SK::INPUT,
        ClipOrdering::UNSORTED,
        win,
        0,
        0,
        &[],
    )?
    .check()?;
    c.change_property32(
        PropMode::REPLACE,
        win,
        atom("_NET_WM_STATE")?,
        AtomEnum::ATOM,
        &[atom("_NET_WM_STATE_ABOVE")?, atom("_NET_WM_STATE_STICKY")?],
    )?;
    c.change_property32(
        PropMode::REPLACE,
        win,
        atom("_NET_WM_DESKTOP")?,
        AtomEnum::CARDINAL,
        &[u32::MAX],
    )?;
    c.map_window(win)?.check()?;
    c.flush()?;
    serve(w.into(), h.into(), |patches| {
        for p in patches {
            // Split below the minimum X11 request size, including protocol headers.
            let rows =
                (c.maximum_request_bytes().saturating_sub(64) / (p.w as usize * 4)).clamp(1, 256);
            for (i, chunk) in p.pixels.chunks(rows * p.w as usize * 4).enumerate() {
                c.put_image(
                    ImageFormat::Z_PIXMAP,
                    pixmap,
                    gc,
                    p.w as u16,
                    (chunk.len() / 4 / p.w as usize) as u16,
                    p.x as i16,
                    (p.y as usize + i * rows) as i16,
                    0,
                    32,
                    chunk,
                )?;
            }
            c.copy_area(
                pixmap, win, gc, p.x as i16, p.y as i16, p.x as i16, p.y as i16, p.w as u16,
                p.h as u16,
            )?;
        }
        c.configure_window(win, &ConfigureWindowAux::new().stack_mode(StackMode::ABOVE))?;
        c.flush()?;
        Ok(())
    })
}

pub fn pointer_device() -> Result<()> {
    use x11rb::protocol::xtest::ConnectionExt as _;
    let (c, screen) = x11rb::connect(None)?;
    let root = c.setup().roots[screen].root;
    c.xtest_get_version(2, 2)?.reply()?;
    super::pointer(|x, y, _, _, click| {
        c.warp_pointer(NONE, root, 0, 0, 0, 0, x.try_into()?, y.try_into()?)?
            .check()?;
        if click {
            for kind in [BUTTON_PRESS_EVENT, BUTTON_RELEASE_EVENT] {
                c.xtest_fake_input(kind, 1, 0, NONE, 0, 0, 0)?.check()?;
            }
        }
        c.flush()?;
        Ok(())
    })
}
