import { mount } from 'svelte'
import App from './App.svelte'
import './style.css'

const path = '/wails/runtime.js'
const runtime = import(/* @vite-ignore */ path)
const call = async (name, ...args) =>
  ((await runtime).Call ?? window.wails.Call).ByName('main.Manager.' + name, ...args)
mount(App, { target: document.getElementById('app'), props: { call } })
document.getElementById('startup').remove()
