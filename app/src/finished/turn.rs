//! Smart Turn v3.2 of Daily, a small Whisper that was taught when a turn is over, in 23 languages. Its file is
//! as it came from <https://huggingface.co/pipecat-ai/smart-turn-v3>; its license is in `LICENSES.txt`.

use std::sync::Arc;

use rten::{Model, ModelOptions, RunOptions, ThreadPool};
use rten_tensor::NdTensor;
use rten_tensor::prelude::*;

use super::Listens;
use super::sound::{FRAMES, MELS, Picture};

static WEIGHTS: &[u8] = include_bytes!("smart-turn-v3.2-cpu.onnx");
/// With 2 it takes a fifth longer, and with 4 it is not faster.
const THREADS: usize = 3;

pub struct SmartTurn {
    model: Model,
    how: RunOptions,
    picture: Picture,
}

impl SmartTurn {
    pub fn new() -> Result<SmartTurn, String> {
        // Only what this model needs, because all that rten can do would make the app much larger.
        let ops = rten::op_registry!(
            Add, Concat, Conv, DequantizeLinear, Div, Erf, Gather, Gemm, LayerNormalization, MatMul, Mul, QuantizeLinear, ReduceSum, Reshape, Shape, Sigmoid, Slice, Softmax, Tanh, Transpose
        );
        let model = ModelOptions::with_ops(ops).load_static_slice(WEIGHTS).map_err(|e| e.to_string())?;
        let how = RunOptions::default().with_thread_pool(Some(Arc::new(ThreadPool::with_num_threads(THREADS))));
        Ok(SmartTurn { model, how, picture: Picture::new() })
    }
}

impl Listens for SmartTurn {
    fn finished(&mut self, turn: &[i16]) -> Result<f32, String> {
        let input = NdTensor::from_data([1, MELS, FRAMES], self.picture.of(turn));
        let out = self.model.run_one(input.into(), Some(self.how.clone())).map_err(|e| e.to_string())?;
        let out: NdTensor<f32, 2> = out.try_into().map_err(|_| "the model for the end of a turn gave something else than a number")?;
        out.iter().next().copied().filter(|p| p.is_finite()).ok_or_else(|| "the model for the end of a turn gave no number".into())
    }
}
