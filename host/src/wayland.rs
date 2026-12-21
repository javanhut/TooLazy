use super::*;
use std::{
    collections::HashMap,
    os::{fd::AsFd, unix::fs::FileExt},
};
use wayland_client::{
    delegate_noop,
    globals::{registry_queue_init, GlobalListContents},
    protocol::{wl_buffer, wl_compositor, wl_region, wl_registry, wl_shm, wl_shm_pool, wl_surface},
    Connection, Dispatch, QueueHandle,
};
use wayland_protocols_wlr::layer_shell::v1::client::{
    zwlr_layer_shell_v1 as shell, zwlr_layer_surface_v1 as layer,
};

#[derive(Default)]
struct State {
    size: Option<(u32, u32)>,
    busy: [bool; 2],
    closed: bool,
}
impl Dispatch<wl_registry::WlRegistry, GlobalListContents> for State {
    fn event(
        _: &mut Self,
        _: &wl_registry::WlRegistry,
        _: wl_registry::Event,
        _: &GlobalListContents,
        _: &Connection,
        _: &QueueHandle<Self>,
    ) {
    }
}
delegate_noop!(State:ignore wl_surface::WlSurface);
delegate_noop!(State:ignore wl_region::WlRegion);
delegate_noop!(State:ignore wl_shm::WlShm);
delegate_noop!(State:ignore wl_shm_pool::WlShmPool);
delegate_noop!(State:ignore wl_compositor::WlCompositor);
delegate_noop!(State:ignore shell::ZwlrLayerShellV1);
impl Dispatch<wl_buffer::WlBuffer, usize> for State {
    fn event(
        s: &mut Self,
        _: &wl_buffer::WlBuffer,
        event: wl_buffer::Event,
        i: &usize,
        _: &Connection,
        _: &QueueHandle<Self>,
    ) {
        if let wl_buffer::Event::Release = event {
            s.busy[*i] = false
        }
    }
}
impl Dispatch<layer::ZwlrLayerSurfaceV1, ()> for State {
    fn event(
        s: &mut Self,
        l: &layer::ZwlrLayerSurfaceV1,
        event: layer::Event,
        _: &(),
        _: &Connection,
        _: &QueueHandle<Self>,
    ) {
        match event {
            layer::Event::Configure {
                serial,
                width,
                height,
            } => {
                l.ack_configure(serial);
                s.size = Some((width, height))
            }
            layer::Event::Closed => s.closed = true,
            _ => (),
        }
    }
}

pub fn run() -> Result<()> {
    let conn = Connection::connect_to_env()?;
    let (globals, mut queue) = registry_queue_init::<State>(&conn)?;
    let q = queue.handle();
    let compositor: wl_compositor::WlCompositor = globals.bind(&q, 1..=4, ())?;
    let shm: wl_shm::WlShm = globals.bind(&q, 1..=1, ())?;
    let ls:shell::ZwlrLayerShellV1=globals.bind(&q,1..=4,()).map_err(|_|"This compositor does not support zwlr_layer_shell_v1. Use a layer-shell compositor or a composited X11 session.")?;
    let surface = compositor.create_surface(&q, ());
    let empty = compositor.create_region(&q, ());
    surface.set_input_region(Some(&empty));
    empty.destroy();
    let role = ls.get_layer_surface(
        &surface,
        None,
        shell::Layer::Overlay,
        "toolazy".into(),
        &q,
        (),
    );
    role.set_anchor(layer::Anchor::all());
    role.set_size(0, 0);
    role.set_exclusive_zone(-1);
    role.set_keyboard_interactivity(layer::KeyboardInteractivity::None);
    surface.commit();
    let mut state = State::default();
    while state.size.is_none() && !state.closed {
        queue.blocking_dispatch(&mut state)?;
    }
    let (w, h) = state.size.ok_or("Overlay rejected")?;
    let size = w
        .checked_mul(h)
        .and_then(|n| n.checked_mul(4))
        .filter(|n| *n > 0 && *n <= 512 * 1024 * 1024)
        .ok_or("Bad output size")?;
    let mut slots = Vec::new();
    for i in 0..2 {
        let f = tempfile::tempfile()?;
        f.set_len(size as u64)?;
        let pool = shm.create_pool(f.as_fd(), size as i32, &q, ());
        let b = pool.create_buffer(
            0,
            w as i32,
            h as i32,
            (4 * w) as i32,
            wl_shm::Format::Argb8888,
            &q,
            i,
        );
        pool.destroy();
        slots.push((f, b, HashMap::new()));
    }
    // Keep only the newest version of each tile per buffer. Never modify a
    // submitted buffer before the compositor releases it.
    serve(w, h, |patches| {
        queue.roundtrip(&mut state)?;
        while state.busy == [true, true] && !state.closed {
            queue.blocking_dispatch(&mut state)?;
        }
        if state.closed || state.size != Some((w, h)) {
            return Err("Output changed. Reopen the overlay.".into());
        }
        let index = state.busy[0] as usize;
        for p in patches {
            surface.damage(p.x as i32, p.y as i32, p.w as i32, p.h as i32);
            for (_, _, pending) in &mut slots {
                pending.insert((p.x, p.y), p.clone());
            }
        }
        let (file, buffer, pending) = &mut slots[index];
        for (_, p) in pending.drain() {
            for (j, row) in p.pixels.chunks_exact(p.w as usize * 4).enumerate() {
                file.write_all_at(row, 4 * ((p.y as u64 + j as u64) * w as u64 + p.x as u64))?;
            }
        }
        surface.attach(Some(buffer), 0, 0);
        state.busy[index] = true;
        surface.commit();
        conn.flush()?;
        Ok(())
    })
}

use wayland_protocols_wlr::virtual_pointer::v1::client::{
    zwlr_virtual_pointer_manager_v1::ZwlrVirtualPointerManagerV1,
    zwlr_virtual_pointer_v1::ZwlrVirtualPointerV1,
};
delegate_noop!(State:ignore ZwlrVirtualPointerManagerV1);
delegate_noop!(State:ignore ZwlrVirtualPointerV1);
pub fn pointer_device() -> Result<()> {
    use wayland_client::protocol::wl_pointer::ButtonState;
    let c = Connection::connect_to_env()?;
    let (globals, mut queue) = registry_queue_init::<State>(&c)?;
    let q = queue.handle();
    let manager: ZwlrVirtualPointerManagerV1 = globals
        .bind(&q, 1..=2, ())
        .map_err(|_| "Wayland compositor does not offer virtual-pointer. Try --preview")?;
    let device = manager.create_virtual_pointer(None, &q, ());
    let mut state = State::default();
    queue.roundtrip(&mut state)?;
    let start = std::time::Instant::now();
    super::pointer(|x, y, w, h, click| {
        let t = start.elapsed().as_millis() as u32;
        device.motion_absolute(t, x, y, w, h);
        device.frame();
        if click {
            for b in [ButtonState::Pressed, ButtonState::Released] {
                device.button(t, 0x110, b);
                device.frame();
            }
        }
        queue.roundtrip(&mut state)?;
        Ok(())
    })
}
