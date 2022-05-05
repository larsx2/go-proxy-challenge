#!/bin/bash

fly launch --region lax --no-deploy --name fly-challenge-eduardo
fly vol create data --region lax
fly secrets set ROOT_PASSWORD=foobar123
fly deploy
