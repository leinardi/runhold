/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * Runhold is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
 */

//! The exec calls a terminal session makes (`execRunner`). An exec is a runtime intervention:
//! it runs a process in a running container and changes nothing the container declares.

use futures_util::future::BoxFuture;
use runhold_docker::{CallContext, Client, ExecOptions, ExecState};
use tokio::io::{AsyncRead, AsyncWrite};

use crate::engine::Failure;

/// A started TTY exec's connection: reads are its output, writes its stdin, dropping it closes it.
pub trait ExecIo: AsyncRead + AsyncWrite + Send + Unpin + 'static {}

impl<T: AsyncRead + AsyncWrite + Send + Unpin + 'static> ExecIo for T {}

/// A started exec: its connection and its ID.
pub type Started = (Box<dyn ExecIo>, String);

/// The engine's exec calls (`execRunner`).
pub trait ExecRunner: Send + Sync {
    /// Creates and attaches a TTY exec of `options` in `container`.
    fn exec_start<'call>(
        &'call self,
        cx: &'call CallContext,
        container: &'call str,
        options: &'call ExecOptions,
    ) -> BoxFuture<'call, Result<Started, Failure>>;

    /// Resizes the exec's TTY.
    fn exec_resize<'call>(
        &'call self,
        cx: &'call CallContext,
        exec_id: &'call str,
        cols: u32,
        rows: u32,
    ) -> BoxFuture<'call, Result<(), Failure>>;

    /// Whether the exec still runs, and its exit code once it has exited.
    fn exec_inspect<'call>(
        &'call self,
        cx: &'call CallContext,
        exec_id: &'call str,
    ) -> BoxFuture<'call, Result<ExecState, Failure>>;

    /// Runs `cmd` in `container` without a TTY and returns its exit code.
    fn exec_run<'call>(
        &'call self,
        cx: &'call CallContext,
        container: &'call str,
        cmd: &'call [String],
    ) -> BoxFuture<'call, Result<i64, Failure>>;
}

impl ExecRunner for Client {
    fn exec_start<'call>(
        &'call self,
        cx: &'call CallContext,
        container: &'call str,
        options: &'call ExecOptions,
    ) -> BoxFuture<'call, Result<Started, Failure>> {
        Box::pin(async move {
            let (stream, id) = self.container_exec_start(cx, container, options).await?;
            Ok((Box::new(stream) as Box<dyn ExecIo>, id))
        })
    }

    fn exec_resize<'call>(
        &'call self,
        cx: &'call CallContext,
        exec_id: &'call str,
        cols: u32,
        rows: u32,
    ) -> BoxFuture<'call, Result<(), Failure>> {
        Box::pin(async move { Ok(self.container_exec_resize(cx, exec_id, cols, rows).await?) })
    }

    fn exec_inspect<'call>(
        &'call self,
        cx: &'call CallContext,
        exec_id: &'call str,
    ) -> BoxFuture<'call, Result<ExecState, Failure>> {
        Box::pin(async move { Ok(self.container_exec_inspect(cx, exec_id).await?) })
    }

    fn exec_run<'call>(
        &'call self,
        cx: &'call CallContext,
        container: &'call str,
        cmd: &'call [String],
    ) -> BoxFuture<'call, Result<i64, Failure>> {
        Box::pin(async move { Ok(self.container_exec_run(cx, container, cmd).await?) })
    }
}
