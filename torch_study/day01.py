'''
Author: wangmingche wangmingche@example.com
Date: 2026-12-02 10:23:03
LastEditors: wangmingche wangmingche@example.com
LastEditTime: 2026-12-02 10:23:15
Description: 
'''
import torch
print(torch.__version__)
print(torch.cuda.is_available())

SwiGLU的基础是Swish激活函数，公式：

Swish(x)=x*